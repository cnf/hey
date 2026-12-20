package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestBinarySendsBearerFromFile builds hey and runs it under script(1), so it
// has a terminal, against a fake endpoint: the token from HEY_API_KEY_FILE
// must arrive as a bearer header and never show up in hey's output.
func TestBinarySendsBearerFromFile(t *testing.T) {
	scriptBin, err := exec.LookPath("script")
	if err != nil {
		t.Skip("script(1) not installed")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "hey")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	keyFile := filepath.Join(dir, "key")
	if err := os.WriteFile(keyFile, []byte("sk-e2e-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	auth := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth <- r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"pong\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()

	// One question from argv; empty stdin on the pty ends the session.
	cmd := exec.Command(scriptBin, "-qec", bin+" ping", "/dev/null")
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + dir,
		"HEY_URL=" + srv.URL + "/v1/chat/completions",
		"HEY_API_KEY_FILE=" + keyFile,
	}
	cmd.Stdin = strings.NewReader("")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("hey: %v\n%s", err, out)
	}
	select {
	case got := <-auth:
		if got != "Bearer sk-e2e-secret" {
			t.Fatalf("Authorization = %q", got)
		}
	default:
		t.Fatalf("no request reached the server; output:\n%s", out)
	}
	if !strings.Contains(string(out), "pong") || strings.Contains(string(out), "sk-e2e-secret") {
		t.Fatalf("output:\n%s", out)
	}
}
