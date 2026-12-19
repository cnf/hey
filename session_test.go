package main

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestSessionIDStablePerWindow(t *testing.T) {
	e := env(map[string]string{"KITTY_PID": "4242", "KITTY_WINDOW_ID": "9"})
	// Overlay: --window names the source window, overriding the overlay's own id.
	if got := sessionID("3", e); got != "hey-4242-3" {
		t.Fatalf("flag: got %q", got)
	}
	if a, b := sessionID("3", e), sessionID("3", e); a != b {
		t.Fatalf("not stable: %q vs %q", a, b)
	}
	// Run directly in a shell: falls back to KITTY_WINDOW_ID.
	if got := sessionID("", e); got != "hey-4242-9" {
		t.Fatalf("env: got %q", got)
	}
}

func TestSessionIDRandomOutsideKitty(t *testing.T) {
	cases := []map[string]string{
		{},                       // not in kitty
		{"KITTY_WINDOW_ID": "3"}, // no pid
		{"KITTY_PID": "1", "KITTY_WINDOW_ID": "@active-kitty-window-id"}, // placeholder not expanded
	}
	for _, c := range cases {
		a, b := sessionID("", env(c)), sessionID("", env(c))
		if a == b || !strings.HasPrefix(a, "hey-") {
			t.Fatalf("%v: want distinct random ids, got %q and %q", c, a, b)
		}
	}
}
