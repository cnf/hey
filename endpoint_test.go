package main

import (
	"strings"
	"testing"
)

func TestEndpointURL(t *testing.T) {
	cases := []struct {
		raw     string
		wantErr string // "" = valid
	}{
		{"http://127.0.0.1:8080/v1/chat/completions", ""},
		{"https://llm.example.com/v1/chat/completions", ""},
		{" http://arbiter.localhost/v1/chat/completions ", ""},
		{"", "HEY_URL is not set"},
		{"arbiter.localhost", "missing http:// or https://; it should be the full endpoint URL, e.g. http://arbiter.localhost/v1/chat/completions"},
		{"localhost:8080", "missing http:// or https://"},
		{"//arbiter.localhost/v1", "missing http:// or https://"},
		{"ftp://host/v1", "must start with http:// or https://, not ftp://"},
		{"http://arbiter.localhost", "has no path; it should be the chat/completions endpoint, e.g. http://arbiter.localhost/v1/chat/completions"},
		{"http://arbiter.localhost/", "has no path"},
		{"http://u:secret@host/v1", "must not contain credentials"},
		{"http://[::1/v1", "is not a valid URL"},
	}
	for _, c := range cases {
		got, err := endpointURL(func(k string) string {
			if k == "HEY_URL" {
				return c.raw
			}
			return ""
		})
		if c.wantErr == "" {
			if err != nil || got != strings.TrimSpace(c.raw) {
				t.Errorf("%q: got %q, %v", c.raw, got, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.wantErr) {
			t.Errorf("%q: err %v, want it to contain %q", c.raw, err, c.wantErr)
		}
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: error leaks credentials: %v", c.raw, err)
		}
	}
}
