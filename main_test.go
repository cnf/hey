package main

import (
	"strings"
	"testing"
)

func TestTrimContextStripsANSI(t *testing.T) {
	got := trimContext("\x1b[31merror:\x1b[0m bad\x1b]133;D\x07\n", 100)
	if got != "error: bad" {
		t.Fatalf("got %q", got)
	}
}

func TestTrimContextKeepsTailOnLineBoundary(t *testing.T) {
	in := strings.Repeat("noise line\n", 50) + "error: the real problem"
	got := trimContext(in, 40)
	if !strings.HasPrefix(got, "[...earlier output truncated...]\n") {
		t.Fatalf("missing marker: %q", got)
	}
	if !strings.HasSuffix(got, "error: the real problem") {
		t.Fatalf("lost the tail: %q", got)
	}
	body := strings.TrimPrefix(got, "[...earlier output truncated...]\n")
	for _, l := range strings.Split(body, "\n") {
		if l != "noise line" && l != "error: the real problem" {
			t.Fatalf("partial line %q", l)
		}
	}
}

func TestFirstMessage(t *testing.T) {
	if got := firstMessage("", "why?"); !strings.Contains(got, "No terminal output") {
		t.Fatalf("got %q", got)
	}
	got := firstMessage("boom", "why?")
	if !strings.Contains(got, "<terminal-output>\nboom\n</terminal-output>") || !strings.HasSuffix(got, "why?") {
		t.Fatalf("got %q", got)
	}
}
