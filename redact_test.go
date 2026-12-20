package main

import (
	"net/http/httptest"
	"strings"
	"testing"

	"hey/internal/chat"
)

// googleKey is shaped like a Google API key: AIza + 35 URL-safe characters.
var googleKey = "AIza" + strings.Repeat("Ab3", 11) + "xy"

func TestRedactShapes(t *testing.T) {
	// Each case must be masked; the surrounding text must survive.
	masked := []struct{ in, mustNotKeep, mustKeep string }{
		// Auth headers, also inside curl -H.
		{`curl -H 'Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.abcdefghijklmnop' https://api.x`, "eyJhbGci", "https://api.x"},
		{`Authorization: Basic dXNlcjpwYXNzd29yZA==`, "dXNlcjpwYXNz", "Authorization:"},
		{`X-API-Key: abcdef0123456789abcdef`, "abcdef0123456789", "X-API-Key:"},
		{`Authorization: Bearer supersecrettoken1234567890`, "supersecrettoken", ""},
		// URL user:password.
		{`postgres://app:hunter2@db.internal:5432/prod`, "hunter2", "postgres://app:[REDACTED]@db.internal:5432/prod"},
		// key=value / JSON / env dumps.
		{`DB_PASSWORD=s3cr3t ./run`, "s3cr3t", "DB_PASSWORD=[REDACTED]"},
		{`{"client_secret": "abc123def", "max_tokens": 4096}`, "abc123def", `"max_tokens": 4096`},
		{`GITHUB_TOKEN=gho_x ./script`, "gho_x", "GITHUB_TOKEN=[REDACTED]"},
		{`access_token: tok_ABC123`, "tok_ABC123", "access_token:"},
		// Flags.
		{`mysql --password=hunter2 -u root`, "hunter2", "--password=[REDACTED]"},
		{`tool --token abcdef123456`, "abcdef123456", "--token [REDACTED]"},
		// Well-known token formats on their own.
		{`key AKIAIOSFODNN7EXAMPLE here`, "AKIAIOSFODNN7EXAMPLE", "key [REDACTED] here"},
		{`git clone https://ghp_A1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q7r8@github.com/x/y`, "ghp_A1b2", "github.com/x/y"},
		{`token is sk-proj-abcdefghijklmnopqrstuvwx`, "sk-proj-abc", "token is"},
		{`sk-ant-api03-abcdefghijklmnopqrstuvwx`, "abcdefghijklmnopqrstuvwx", "[REDACTED]"},
		{"key " + googleKey + " end", googleKey, "key [REDACTED] end"},
		{`slack xoxb-1234567890-abcdefghij`, "xoxb-1234567890", "[REDACTED]"},
		{`glpat-abcdefghijklmnopqrst`, "abcdefghijklmnopqrst", "[REDACTED]"},
		{`npm_abcdefghijklmnopqrstuvwxyz0123456789`, "abcdefghijklmnopqrstuvwxyz", "[REDACTED]"},
	}
	for _, c := range masked {
		got, n := redact(c.in)
		if n == 0 || strings.Contains(got, c.mustNotKeep) || !strings.Contains(got, c.mustKeep) {
			t.Errorf("redact(%q)\n = %q (%d)", c.in, got, n)
		}
	}
}

func TestRedactPrivateKeyBlock(t *testing.T) {
	in := "before\n-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXk\nAAAA\n-----END OPENSSH PRIVATE KEY-----\nafter"
	got, n := redact(in)
	if n != 1 || strings.Contains(got, "b3BlbnNzaC1rZXk") || !strings.Contains(got, "before") || !strings.Contains(got, "after") {
		t.Fatalf("got %q (%d)", got, n)
	}
	if !strings.Contains(got, "[REDACTED PRIVATE KEY]") {
		t.Fatalf("got %q", got)
	}
}

func TestRedactLeavesOrdinaryTextAlone(t *testing.T) {
	// Things that look a bit like secrets but are not must not be touched, or
	// the model loses real diagnostic content.
	plain := []string{
		"error: cannot find -lfoo",
		"compiling with 4096 max_tokens and 3 retries",
		"? max_tokens=4096",
		"PWD=/home/u/proj",
		"tests passed: 12, failed: 0",
		"git push origin main",
		"the password prompt appeared",
		"security advisory CVE-2024-1234",
		"see token.go:42 for details",
		"a commit: 1234567890abcdef1234567890abcdef12345678",
	}
	for _, s := range plain {
		if got, n := redact(s); got != s || n != 0 {
			t.Errorf("redact(%q) = %q (%d), want unchanged", s, got, n)
		}
	}
}

func TestRedactNote(t *testing.T) {
	if redactNote(0) != "" || redactNote(1) != "redacted 1 secret-looking value before sending" ||
		redactNote(3) != "redacted 3 secret-looking values before sending" {
		t.Fatal("note wording")
	}
}

// TestConverseRedactsOnTheWire drives the whole loop with a redactor and
// checks what actually reached the fake server: context, first question and a
// follow-up with a secret typed at the hey> prompt. The fake server received
// the requests regardless of the redactor, so this is what went on the wire.
func TestConverseRedactsOnTheWire(t *testing.T) {
	model := &scriptedModel{t: t, script: [][]string{{text("answer 1")}, {text("answer 2")}}}
	srv := httptest.NewServer(model)
	defer srv.Close()
	var out, errOut strings.Builder
	client := &chat.Client{URL: srv.URL}
	preamble := "Last command (failed, exit status 1):\n<command>\ncurl -H 'Authorization: Bearer abcdef1234567890abcdef' https://x\n</command>\n\nOutput of the last command:\n<terminal-output>\npostgres://app:hunter2@db/prod\n</terminal-output>"
	questions := "why did this fail? my key is sk-ant-abcdefghijklmnopqrstuvwx\nand this one? password=s3cr3t\n"
	err := converse(client, nil, preamble, "", "", nil, strings.NewReader(questions), &out, &errOut, options{}, redact)
	if err != nil {
		t.Fatal(err)
	}
	if errOut.Len() != 0 {
		t.Fatalf("stderr: %s", errOut.String())
	}
	wire := ""
	for _, r := range model.requests {
		for _, m := range r.Messages {
			wire += m.Content + "\n"
		}
	}
	for _, secret := range []string{"abcdef1234567890abcdef", "hunter2", "sk-ant-abcdefghijklmnopqrstuvwx", "s3cr3t"} {
		if strings.Contains(wire, secret) {
			t.Errorf("secret %q reached the server:\n%s", secret, wire)
		}
	}
	if !strings.Contains(wire, "https://x") || !strings.Contains(wire, "why did this fail?") || !strings.Contains(wire, "and this one?") {
		t.Errorf("redaction ate real content:\n%s", wire)
	}
	if !strings.Contains(out.String(), "secret-looking values") {
		t.Errorf("no redaction note shown to the user:\n%s", out.String())
	}
}
