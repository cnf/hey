package shellstate

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPathMatchesHookFallbacks(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000", "TMPDIR": "/t"}, "/run/user/1000/hey/42-7"},
		{map[string]string{"TMPDIR": "/t"}, "/t/hey/42-7"},
		{map[string]string{}, "/tmp/hey/42-7"},
	}
	for _, c := range cases {
		if got := Path(env(c.env), "42", "7"); got != c.want {
			t.Errorf("%v: got %q, want %q", c.env, got, c.want)
		}
	}
}

func TestRead(t *testing.T) {
	dir := t.TempDir()
	write := func(s string) string {
		p := filepath.Join(dir, "state")
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	st, ok := Read(write("v1\x001\x00/src\x00make\nall"))
	if !ok || st != (State{Command: "make\nall", Status: "1", Cwd: "/src"}) {
		t.Fatalf("v1: got %+v, %v", st, ok)
	}
	st, ok = Read(write("v2\x000\x00/src\x00ll x\x00ls -la x"))
	if !ok || st != (State{Command: "ll x", Expanded: "ls -la x", Status: "0", Cwd: "/src"}) {
		t.Fatalf("v2: got %+v, %v", st, ok)
	}
	for _, bad := range []string{
		"", "v3\x000\x00/\x00ls\x00ls", "v2\x000\x00/\x00ls", "v1\x000\x00/\x00ls\x00ls",
		"v1\x000\x00/", "v1\x000\x00/\x00", "v2\x000\x00/\x00\x00ls",
	} {
		if _, ok := Read(write(bad)); ok {
			t.Errorf("%q: want no state", bad)
		}
	}
	if _, ok := Read(filepath.Join(dir, "missing")); ok {
		t.Error("missing file: want no state")
	}

	st, _ = Read(write("v1\x000\x00/\x00" + strings.Repeat("x", MaxCommand+10)))
	if !strings.HasSuffix(st.Command, "[...command truncated...]") || len(st.Command) > MaxCommand+40 {
		t.Errorf("not truncated: len %d", len(st.Command))
	}
}

// runZsh runs an interactive zsh with the hook sourced in root, feeding script
// on stdin, as if inside kitty window 7 of kitty pid 4242. The interactive
// shell's own exit status is ignored: at EOF it is just the last command's.
func runZsh(t *testing.T, root, script string) (statePath, workDir, stdout string) {
	t.Helper()
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not installed")
	}
	hook, err := filepath.Abs("../../shell/hey.zsh")
	if err != nil {
		t.Fatal(err)
	}
	run := filepath.Join(root, "run")
	workDir = filepath.Join(root, "work")
	if err := os.MkdirAll(filepath.Join(workDir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	statePath = filepath.Join(run, "hey", "4242-7")

	cmd := exec.Command(zsh, "-f", "-i")
	cmd.Dir = workDir
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + root,
		"XDG_RUNTIME_DIR=" + run,
		"KITTY_PID=4242",
		"KITTY_WINDOW_ID=7",
	}
	cmd.Stdin = strings.NewReader("source " + hook + "\n" + script)
	out, err := cmd.Output()
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		t.Fatalf("zsh: %v\n%s", err, out)
	}
	return statePath, workDir, string(out)
}

func tempRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestHookRecordsLastCommand(t *testing.T) {
	// A multi-line command that fails, then a blank Enter.
	path, work, _ := runZsh(t, tempRoot(t), "cd sub\nprint -r -- 'a\nb'; false\n\n")
	st, ok := Read(path)
	want := State{
		Command:  "print -r -- 'a\nb'; false",
		Expanded: "print -r -- 'a\nb'\nfalse", // zsh's normalised full text
		Status:   "1",
		Cwd:      filepath.Join(work, "sub"),
	}
	if !ok || st != want {
		t.Fatalf("got %+v (%v), want %+v", st, ok, want)
	}
}

func TestHookExpandsAliases(t *testing.T) {
	path, _, _ := runZsh(t, tempRoot(t), "alias ll='ls -la'\nll / >/dev/null\n")
	st, ok := Read(path)
	if !ok || st.Command != "ll / >/dev/null" || !strings.HasPrefix(st.Expanded, "ls -la /") {
		t.Fatalf("got %+v (%v)", st, ok)
	}
}

func TestHookMarksRunningCommand(t *testing.T) {
	// While cat runs, the file already names it, with no status yet.
	_, work, out := runZsh(t, tempRoot(t), "cat -v -- $_hey_state\n")
	want := "v2^@^@" + work + "^@cat -v -- $_hey_state^@"
	if !strings.Contains(out, want) {
		t.Fatalf("stdout %q lacks %q", out, want)
	}
}

func TestHookClearsStateOnStart(t *testing.T) {
	// The first shell leaves a record; a fresh shell in the same window clears it
	// before running anything.
	root := tempRoot(t)
	path, _, _ := runZsh(t, root, "true\n")
	if _, ok := Read(path); !ok {
		t.Fatal("first shell recorded nothing")
	}
	runZsh(t, root, "")
	if _, ok := Read(path); ok {
		t.Fatal("fresh shell kept a last command")
	}
}

func TestHookInactiveOutsideKitty(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not installed")
	}
	hook, err := filepath.Abs("../../shell/hey.zsh")
	if err != nil {
		t.Fatal(err)
	}
	root := tempRoot(t)
	cmd := exec.Command(zsh, "-f", "-i")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + root, "XDG_RUNTIME_DIR=" + root}
	cmd.Stdin = strings.NewReader("source " + hook + "\ntrue\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("zsh: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(root, "hey")); !os.IsNotExist(err) {
		t.Fatalf("hook wrote state outside kitty (stat err %v)", err)
	}
}

// TestHookSkipsHey checks that running hey (typed form) doesn't overwrite the
// record of the command it asks about, in any of the ways it can be spelled.
func TestHookSkipsHey(t *testing.T) {
	dir := tempRoot(t)
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	// A stand-in hey that only proves it ran.
	if err := os.WriteFile(filepath.Join(bin, "hey"), []byte("#!/bin/sh\necho ran-hey \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	script := "PATH=" + bin + ":$PATH\n" +
		"false\n" +
		"hey what is this?\n" + // alias → noglob hey; the ? must not glob
		"noglob hey again\n" +
		bin + "/hey by path\n" +
		"\\hey bypassing the alias\n"
	path, _, out := runZsh(t, tempRoot(t), script)
	st, ok := Read(path)
	if !ok || st.Command != "false" || st.Status != "1" {
		t.Fatalf("hey overwrote the last command: %+v (%v)", st, ok)
	}
	for _, want := range []string{"ran-hey what is this?", "ran-hey again", "ran-hey by path", "ran-hey bypassing the alias"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "no matches found") {
		t.Errorf("zsh globbed the ?:\n%s", out)
	}
}

func TestHookStillRecordsHeyLikeCommands(t *testing.T) {
	path, _, _ := runZsh(t, tempRoot(t), "print -r -- hey\n")
	if st, ok := Read(path); !ok || st.Command != "print -r -- hey" {
		t.Fatalf("got %+v (%v)", st, ok)
	}
}

func TestHookAliasOutsideKitty(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not installed")
	}
	hook, err := filepath.Abs("../../shell/hey.zsh")
	if err != nil {
		t.Fatal(err)
	}
	root := tempRoot(t)
	cmd := exec.Command(zsh, "-f", "-i")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + root}
	cmd.Stdin = strings.NewReader("source " + hook + "\nprint -r -- ${aliases[hey]}\nalias hey=myhey\nsource " + hook + "\nprint -r -- ${aliases[hey]}\n")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("zsh: %v\n%s", err, out)
	}
	if got := strings.Fields(string(out)); len(got) < 3 || got[0] != "noglob" || got[len(got)-1] != "myhey" {
		t.Fatalf("aliases: %q (want noglob hey, then the user's own alias kept)", out)
	}
}
