package manpage

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct {
		line string
		want []string // candidates; nil = nothing to look up
	}{
		{"ls -la /", []string{"ls"}},
		{"git rebase -i HEAD~3", []string{"git-rebase", "git"}},
		{"git -C dir rebase", []string{"git"}},
		{"sudo -E make install", []string{"make-install", "make"}},
		{"sudo -u bob systemctl restart x", []string{"systemctl-restart", "systemctl"}},
		{"FOO=1 BAR=2 cargo build --release", []string{"cargo-build", "cargo"}},
		{"env -i PATH=/bin FOO=x rsync -av a b", []string{"rsync"}},
		{"time nice -n 5 make", []string{"make"}},
		{"timeout 5 curl -s http://x", []string{"curl"}},
		{"/usr/bin/ssh -v host", []string{"ssh"}},
		{"noglob hey what?", []string{"hey"}},
		{"cat file.txt | grep foo", []string{"cat"}},
		{"make 2>&1", []string{"make"}},
		{"(cd sub && make)", []string{"cd-sub", "cd"}},
		{`"my tool" --x`, nil},
		{"tar xzf a.tgz; ls", []string{"tar-xzf", "tar"}},
		{"FOO=1", nil},
		{"sudo", nil},
		{"", nil},
		{"rm -rf $(echo x)", []string{"rm"}},
		{"evil;-P sh", []string{"evil"}},
		{"-P", nil},
	}
	for _, c := range cases {
		got, ok := Parse(c.line)
		if c.want == nil {
			if ok {
				t.Errorf("%q: want nothing, got %+v", c.line, got)
			}
			continue
		}
		if !ok || !reflect.DeepEqual(got.Candidates, c.want) {
			t.Errorf("%q: got %v (%v), want %v", c.line, got.Candidates, ok, c.want)
		}
	}
}

func TestValidNameRejectsOptionsAndPaths(t *testing.T) {
	for _, bad := range []string{"", "-P", "--html=x", "a/b", "../x", "a b", "x;y", "$(x)", ".hidden", strings.Repeat("a", 65)} {
		if ValidName(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
	for _, good := range []string{"git-rebase", "ls", "g++", "python3.12", "systemd.unit", "_x"} {
		if !ValidName(good) {
			t.Errorf("%q rejected", good)
		}
	}
}

func TestLookupTriesCandidatesInOrder(t *testing.T) {
	var calls [][]string
	run := func(_ context.Context, args ...string) ([]byte, error) {
		calls = append(calls, args)
		if args[len(args)-1] == "git" {
			return []byte("GIT(1)\n\nN\bNA\bAM\bME\bE\n     git - the stupid content tracker\n"), nil
		}
		return nil, ErrNotFound
	}
	p, err := Lookup(context.Background(), run, []string{"git-frob", "-P", "git"})
	if err != nil || p.Name != "git" || !strings.Contains(p.Text, "NAME\n     git - the stupid") {
		t.Fatalf("got %+v, %v", p, err)
	}
	want := [][]string{{"-P", "cat", "--", "git-frob"}, {"-P", "cat", "--", "git"}}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls %v, want %v (invalid names must never reach man)", calls, want)
	}

	if _, err := Lookup(context.Background(), run, []string{"nope"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	boom := errors.New("boom")
	failing := func(context.Context, ...string) ([]byte, error) { return nil, boom }
	if _, err := Lookup(context.Background(), failing, []string{"x"}); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

func TestClean(t *testing.T) {
	in := "B\bBO\bOL\bLD\bD _\bu_\bn \x1b[1mbold\x1b[0m  \n\n\n\nnext\n"
	if got := Clean(in); got != "BOLD un bold\n\nnext" {
		t.Fatalf("got %q", got)
	}
}

func TestExcerpt(t *testing.T) {
	text := "line one\nline two\nline three"
	if got, cut := Excerpt(text, 100); got != text || cut {
		t.Fatalf("short: %q %v", got, cut)
	}
	if got, cut := Excerpt(text, 14); got != "line one" || !cut {
		t.Fatalf("cut: %q %v", got, cut)
	}
}

// TestExecManReal runs the real man against a page in a temp MANPATH.
func TestExecManReal(t *testing.T) {
	if _, err := exec.LookPath("man"); err != nil {
		t.Skip("man not installed")
	}
	dir := t.TempDir()
	page := ".TH FROB 1\n.SH NAME\nfrob \\- frobnicate things\n.SH OPTIONS\n.TP\n.B \\-v\nBe verbose.\n"
	if err := os.MkdirAll(filepath.Join(dir, "man1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "man1", "frob.1"), []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MANPATH", dir)

	p, err := Lookup(context.Background(), ExecMan, []string{"frob-nope", "frob"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "frob" || !strings.Contains(p.Text, "frob - frobnicate things") || !strings.Contains(p.Text, "Be verbose.") {
		t.Fatalf("got %+v", p)
	}
	if strings.ContainsAny(p.Text, "\b\x1b") {
		t.Fatalf("formatting left in %q", p.Text)
	}
	if _, err := Lookup(context.Background(), ExecMan, []string{"definitely-not-a-page"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing page: err = %v", err)
	}
}
