package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"hey/internal/chat"
	"hey/internal/manpage"
	"hey/internal/shellstate"
)

var testNotes = &manpage.Source{Dir: "/home/u/.config/man", Section: "um"}

func TestNotesSource(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		env  map[string]string
		want *manpage.Source
		warn bool
	}{
		{map[string]string{}, nil, false},
		{map[string]string{"HEY_NOTES_DIR": "/home/u/.config/man"}, testNotes, false},
		{map[string]string{"HEY_NOTES_DIR": "~/.config/man/", "HOME": "/home/u"}, testNotes, false},
		{map[string]string{"HEY_NOTES_DIR": "/n", "HEY_NOTES_SECTION": "notes"}, &manpage.Source{Dir: "/n", Section: "notes"}, false},
		{map[string]string{"HEY_NOTES_DIR": "relative/dir"}, nil, true},
		{map[string]string{"HEY_NOTES_DIR": "/n", "HEY_NOTES_SECTION": "-P sh"}, nil, true},
	}
	for _, c := range cases {
		got, warn := notesSource(env(c.env))
		if !reflect.DeepEqual(got, c.want) || (warn != "") != c.warn {
			t.Errorf("%v: got %+v, warn %q", c.env, got, warn)
		}
	}
}

func TestSourceArgs(t *testing.T) {
	man := &fakeMan{notes: map[string]string{"git": "NAME\n     git - my notes"}}
	if _, err := manpage.LookupIn(context.Background(), man.run, *testNotes, []string{"git"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"-P", "cat", "-M", "/home/u/.config/man", "-s", "um", "--", "git"}
	if !reflect.DeepEqual(man.args[0], want) {
		t.Fatalf("args %q, want %q", man.args[0], want)
	}
	bad := manpage.Source{Dir: "/n", Section: "um um"}
	if _, err := manpage.LookupIn(context.Background(), man.run, bad, []string{"git"}); err == nil || len(man.args) != 1 {
		t.Fatalf("invalid source reached man: %v %v", err, man.args)
	}
}

func TestGatherContextWithNotes(t *testing.T) {
	man := &fakeMan{
		pages: map[string]string{"git-rebase": "NAME\n     git-rebase - reapply"},
		notes: map[string]string{"git": "NAME\n     git - my notes\n\nNOTES\n     always rebase -i"},
	}
	last := &shellstate.State{Command: "git rebase -i", Expanded: "git rebase -i", Status: "1"}
	tc := gatherContext(context.Background(), last, "", man.run, testNotes)

	// System page and notes each fall back from git-rebase to git on their own.
	if want := []string{"git-rebase", "notes:git-rebase", "notes:git"}; !reflect.DeepEqual(man.asked, want) {
		t.Fatalf("asked %v, want %v", man.asked, want)
	}
	pre := tc.preamble()
	notesAt, manAt := strings.Index(pre, `<notes name="git">`), strings.Index(pre, `<manpage name="git-rebase">`)
	if notesAt < 0 || manAt < 0 || notesAt > manAt || !strings.Contains(pre, "always rebase -i") {
		t.Fatalf("preamble (notes must come before the man page):\n%s", pre)
	}
	var status strings.Builder
	tc.status(&status)
	if !strings.Contains(status.String(), "(using man git-rebase)") || !strings.Contains(status.String(), "(using your notes on git)") {
		t.Fatalf("status %q", status.String())
	}
}

func TestGatherContextNotesOnly(t *testing.T) {
	man := &fakeMan{notes: map[string]string{"hydrabus": "NAME\n     hydrabus - my board"}}
	tc := gatherContext(context.Background(), &shellstate.State{Command: "hydrabus -x", Status: "0"}, "", man.run, testNotes)
	pre := tc.preamble()
	if !strings.Contains(pre, `<notes name="hydrabus">`) || !strings.Contains(pre, "only the user's notes above") ||
		strings.Contains(pre, "don't guess") {
		t.Fatalf("preamble:\n%s", pre)
	}
	var status strings.Builder
	tc.status(&status)
	if strings.Contains(status.String(), "no man page") || !strings.Contains(status.String(), "your notes on hydrabus") {
		t.Fatalf("status %q", status.String())
	}
}

func TestToolReadsNotes(t *testing.T) {
	man := &fakeMan{
		pages: map[string]string{"git": "NAME\n     git - system"},
		notes: map[string]string{"git": "NAME\n     git - my notes"},
	}
	var status strings.Builder
	tb := newToolbox(man.run, testNotes, &status)
	if !strings.Contains(string(tb.tools()[0].Function.Parameters), `"notes"`) {
		t.Fatal("source argument not offered with notes configured")
	}
	call := func(args string) string {
		return tb.call(context.Background(), chat.ToolCall{Function: chat.FunctionCall{Name: "get_manpage", Arguments: args}})
	}
	if got := call(`{"name":"git","source":"notes"}`); !strings.Contains(got, "my notes") {
		t.Fatalf("notes: %q", got)
	}
	if got := call(`{"name":"git"}`); !strings.Contains(got, "system") {
		t.Fatalf("system: %q", got)
	}
	if got := call(`{"name":"ls","source":"notes"}`); !strings.Contains(got, `no notes page for "ls"`) {
		t.Fatalf("missing notes: %q", got)
	}
	if got := call(`{"name":"git","source":"/etc"}`); !strings.Contains(got, `source must be`) {
		t.Fatalf("bad source: %q", got)
	}
	if !strings.Contains(status.String(), "(reading your notes on git)") {
		t.Fatalf("status %q", status.String())
	}

	plain := newToolbox(man.run, nil, &status)
	if strings.Contains(string(plain.tools()[0].Function.Parameters), `"source"`) {
		t.Fatal("source argument offered without notes")
	}
	got := plain.call(context.Background(), chat.ToolCall{Function: chat.FunctionCall{Name: "get_manpage", Arguments: `{"name":"git","source":"notes"}`}})
	if !strings.Contains(got, "no notes pages configured") {
		t.Fatalf("notes without config: %q", got)
	}
}

// TestNotesRealMan reads a notes page from a temp dir with the real man,
// with MANPATH and MANSECT set to things that must not matter.
func TestNotesRealMan(t *testing.T) {
	if _, err := exec.LookPath("man"); err != nil {
		t.Skip("man not installed")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "manum"), 0o700); err != nil {
		t.Fatal(err)
	}
	page := ".TH HYDRABUS um\n.SH NAME\nhydrabus \\- my notes on the board\n.SH NOTES\nuse 115200 baud\n"
	if err := os.WriteFile(filepath.Join(dir, "manum", "hydrabus.um"), []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MANPATH", t.TempDir())
	t.Setenv("MANSECT", "1")

	src := manpage.Source{Dir: dir, Section: "um"}
	p, err := manpage.LookupIn(context.Background(), manpage.ExecMan, src, []string{"hydrabus"})
	if err != nil || !strings.Contains(p.Text, "use 115200 baud") {
		t.Fatalf("got %+v, %v", p, err)
	}
	if _, err := manpage.LookupIn(context.Background(), manpage.ExecMan, src, []string{"ls"}); err == nil {
		t.Fatal("found a notes page that doesn't exist")
	}
}
