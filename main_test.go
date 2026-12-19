package main

import (
	"strings"
	"testing"

	"hey/internal/shellstate"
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
	if got := firstMessage("", "why?"); !strings.Contains(got, "No terminal context") {
		t.Fatalf("got %q", got)
	}
	if got := firstMessage("ctx", "why?"); got != "ctx\n\nwhy?" {
		t.Fatalf("got %q", got)
	}
}

func TestPreamble(t *testing.T) {
	failed := &shellstate.State{Command: "make all", Status: "2", Cwd: "/src"}
	cases := []struct {
		name     string
		last     *shellstate.State
		captured string
		want     string
	}{
		{"nothing", nil, "", ""},
		{"output only", nil, "boom", "Output of the last command:\n<terminal-output>\nboom\n</terminal-output>"},
		{"command only", failed, "",
			"Last command (failed, exit status 2), run in /src:\n<command>\nmake all\n</command>"},
		{"both", &shellstate.State{Command: "ls", Status: "0", Cwd: "/"}, "a b",
			"Last command (succeeded, exit status 0), run in /:\n<command>\nls\n</command>\n\n" +
				"Output of the last command:\n<terminal-output>\na b\n</terminal-output>"},
		{"running", &shellstate.State{Command: "sleep 9"}, "",
			"Last command (still running):\n<command>\nsleep 9\n</command>"},
	}
	for _, c := range cases {
		if got := preamble(c.last, c.captured); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}
