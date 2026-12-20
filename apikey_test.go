package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPIKey(t *testing.T) {
	files := map[string]string{
		"/k/good":   "sk-abc123\n",
		"/k/empty":  "  \n",
		"/k/spaced": "sk-abc 123\n",
		"/k/two":    "sk-abc\nsk-def\n",
	}
	read := func(p string) ([]byte, error) {
		if s, ok := files[p]; ok {
			return []byte(s), nil
		}
		return nil, os.ErrNotExist
	}
	cases := []struct {
		env     map[string]string
		want    string
		wantErr string
	}{
		{map[string]string{}, "", ""},
		{map[string]string{"HEY_API_KEY": " sk-env \n"}, "sk-env", ""},
		{map[string]string{"HEY_API_KEY_FILE": "/k/good"}, "sk-abc123", ""},
		{map[string]string{"HEY_API_KEY": "a", "HEY_API_KEY_FILE": "/k/good"}, "", "not both"},
		{map[string]string{"HEY_API_KEY_FILE": "/k/missing"}, "", "reading HEY_API_KEY_FILE"},
		{map[string]string{"HEY_API_KEY_FILE": "/k/empty"}, "", "is empty"},
		{map[string]string{"HEY_API_KEY_FILE": "/k/spaced"}, "", "whitespace"},
		{map[string]string{"HEY_API_KEY_FILE": "/k/two"}, "", "whitespace"},
		{map[string]string{"HEY_API_KEY": "sk\x00x"}, "", "control"},
	}
	for _, c := range cases {
		got, err := apiKey(func(k string) string { return c.env[k] }, read)
		if c.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%v: err %v, want %q", c.env, err, c.wantErr)
			}
			for _, secret := range []string{"sk-abc", "sk-def", "sk-env"} {
				if err != nil && strings.Contains(err.Error(), secret) {
					t.Errorf("%v: error leaks the token: %v", c.env, err)
				}
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%v: got %q, %v; want %q", c.env, got, err, c.want)
		}
	}
}

func TestInsecureKeyURL(t *testing.T) {
	for raw, insecure := range map[string]bool{
		"http://127.0.0.1:8888/v1/chat/completions": false,
		"http://localhost:8888/v1":                  false,
		"http://[::1]:8888/v1":                      false,
		"https://llm.example.com/v1":                false,
		"http://llm.example.com/v1":                 true,
		"http://192.168.1.5:8888/v1":                true,
	} {
		if got := insecureKeyURL(raw) != ""; got != insecure {
			t.Errorf("%s: insecure = %v, want %v", raw, got, insecure)
		}
	}
}

func TestReadKeyFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "key")
	if err := os.WriteFile(p, []byte("sk-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := readKeyFile(p)
	if err != nil || string(b) != "sk-file\n" {
		t.Fatalf("got %q, %v", b, err)
	}

	big := filepath.Join(dir, "big")
	if err := os.WriteFile(big, make([]byte, maxKeyFile+100), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = apiKey(func(k string) string {
		if k == "HEY_API_KEY_FILE" {
			return big
		}
		return ""
	}, readKeyFile)
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("oversized file: %v", err)
	}

	if _, err := readKeyFile(filepath.Join(dir, "nope")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing: %v", err)
	}
}
