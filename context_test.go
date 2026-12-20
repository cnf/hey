package main

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"hey/internal/manpage"
	"hey/internal/shellstate"
)

// fakeMan has system pages in pages and notes pages (looked up with -M and
// -s) in notes, and records what it was asked for: the page name, prefixed
// with "notes:" for notes lookups.
type fakeMan struct {
	pages map[string]string
	notes map[string]string
	asked []string
	args  [][]string
}

func (f *fakeMan) run(_ context.Context, args ...string) ([]byte, error) {
	name := args[len(args)-1]
	f.args = append(f.args, args)
	pages := f.pages
	for _, a := range args {
		if a == "-M" {
			pages, name = f.notes, "notes:"+name
			break
		}
	}
	f.asked = append(f.asked, name)
	if p, ok := pages[strings.TrimPrefix(name, "notes:")]; ok {
		return []byte(p), nil
	}
	return nil, manpage.ErrNotFound
}

func TestPreambleWithoutManPage(t *testing.T) {
	failed := &shellstate.State{Command: "make all", Status: "2", Cwd: "/src"}
	cases := []struct {
		name string
		tc   terminalContext
		want string
	}{
		{"nothing", terminalContext{}, ""},
		{"output only", terminalContext{captured: "boom"},
			"Output of the last command:\n<terminal-output>\nboom\n</terminal-output>"},
		{"command only", terminalContext{last: failed},
			"Last command (failed, exit status 2), run in /src:\n<command>\nmake all\n</command>"},
		{"both", terminalContext{last: &shellstate.State{Command: "ls", Status: "0", Cwd: "/"}, captured: "a b"},
			"Last command (succeeded, exit status 0), run in /:\n<command>\nls\n</command>\n\n" +
				"Output of the last command:\n<terminal-output>\na b\n</terminal-output>"},
		{"running", terminalContext{last: &shellstate.State{Command: "sleep 9"}},
			"Last command (still running):\n<command>\nsleep 9\n</command>"},
	}
	for _, c := range cases {
		if got := c.tc.preamble(); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestGatherContextUsesExpandedCommand(t *testing.T) {
	man := &fakeMan{pages: map[string]string{"git-rebase": "GIT-REBASE(1)\n\nNAME\n     git-rebase - reapply commits\n"}}
	last := &shellstate.State{Command: "grb -i HEAD~3", Expanded: "git rebase -i HEAD~3", Status: "1", Cwd: "/r"}
	tc := gatherContext(context.Background(), last, "error: could not apply", man.run, nil)

	if !reflect.DeepEqual(man.asked, []string{"git-rebase"}) {
		t.Fatalf("asked man for %v", man.asked)
	}
	got := tc.preamble()
	for _, want := range []string{
		"<command>\ngrb -i HEAD~3\n</command>", // the model sees what was typed
		"Start of the man page for that command:\n<manpage name=\"git-rebase\">\nGIT-REBASE(1)\n\nNAME\n     git-rebase - reapply commits\n</manpage>",
		"<terminal-output>\nerror: could not apply\n</terminal-output>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("preamble lacks %q:\n%s", want, got)
		}
	}
	// Order: command, man page, output.
	cmdAt, manAt, outAt := strings.Index(got, "<command>"), strings.Index(got, "<manpage"), strings.Index(got, "<terminal-output>")
	if cmdAt > manAt || manAt > outAt {
		t.Errorf("wrong order:\n%s", got)
	}

	var status strings.Builder
	tc.status(&status)
	if s := status.String(); !strings.Contains(s, "(command: grb -i HEAD~3)") || !strings.Contains(s, "(using man git-rebase)") {
		t.Errorf("status %q", s)
	}
}

func TestGatherContextTruncatesLongPage(t *testing.T) {
	long := "NAME\n     big - a big page\n" + strings.Repeat("     --option   does a thing\n", 1000)
	man := &fakeMan{pages: map[string]string{"big": long}}
	tc := gatherContext(context.Background(), &shellstate.State{Command: "big", Status: "0"}, "", man.run, nil)

	got := tc.preamble()
	if !strings.Contains(got, `<manpage name="big" truncated="true">`) || !strings.Contains(got, "(truncated;") {
		t.Fatalf("not marked truncated:\n%.300s", got)
	}
	open := strings.Index(got, `truncated="true">`) + len(`truncated="true">`) + 1
	body := got[open:strings.Index(got, "\n</manpage>")]
	if len(body) > manExcerpt || !strings.HasPrefix(body, "NAME\n     big - a big page") {
		t.Fatalf("excerpt is %d bytes (max %d) or lost the start: %.60q", len(body), manExcerpt, body)
	}
}

func TestGatherContextNoManPage(t *testing.T) {
	man := &fakeMan{}
	tc := gatherContext(context.Background(), &shellstate.State{Command: "frobctl --x", Status: "1"}, "", man.run, nil)

	if !strings.Contains(tc.preamble(), `There is no man page for "frobctl"`) {
		t.Fatalf("preamble:\n%s", tc.preamble())
	}
	var status strings.Builder
	tc.status(&status)
	if !strings.Contains(status.String(), "(no man page for frobctl)") {
		t.Fatalf("status %q", status.String())
	}
}

func TestGatherContextWithoutCommand(t *testing.T) {
	man := &fakeMan{}
	tc := gatherContext(context.Background(), nil, "out", man.run, nil)
	if len(man.asked) != 0 || tc.page != nil || tc.noPage {
		t.Fatalf("looked something up without a command: %+v %v", tc, man.asked)
	}
	var status strings.Builder
	tc.status(&status)
	if status.Len() != 0 {
		t.Fatalf("status %q", status.String())
	}
}

func TestOneLine(t *testing.T) {
	if got := oneLine("a\nb", 10); got != "a…" {
		t.Errorf("got %q", got)
	}
	if got := oneLine("abcdef", 3); got != "abc…" {
		t.Errorf("got %q", got)
	}
	if got := oneLine("abc", 3); got != "abc" {
		t.Errorf("got %q", got)
	}
}
