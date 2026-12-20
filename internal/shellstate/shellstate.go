// Package shellstate reads the per-window file that shell/hey.zsh writes: the
// last command line, its exit status and the directory it ran in.
package shellstate

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// MaxCommand caps how much of a command line is kept (long heredocs, pastes).
const MaxCommand = 4096

// State is the last command recorded by the shell hook.
type State struct {
	Command  string // as typed
	Expanded string // with aliases expanded; "" from older hooks
	Status   string // exit status; "" while the command is still running
	Cwd      string
}

// Path is the state file for a kitty window. It must match the path in
// shell/hey.zsh: ${XDG_RUNTIME_DIR:-${TMPDIR:-/tmp}}/hey/<pid>-<window>.
func Path(getenv func(string) string, pid, window string) string {
	dir := getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = getenv("TMPDIR")
	}
	if dir == "" {
		dir = "/tmp"
	}
	return filepath.Join(dir, "hey", pid+"-"+window)
}

// Read returns the recorded state, or false when there is none (no file, an
// empty file from a fresh shell, or an unknown format). It accepts v2 files
// and v1 files, which shells that loaded an older hook still write.
func Read(path string) (State, bool) {
	f, err := os.Open(path)
	if err != nil {
		return State{}, false
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, 64*1024))
	if err != nil {
		return State{}, false
	}
	parts := strings.Split(string(b), "\x00")
	var st State
	switch {
	case len(parts) == 4 && parts[0] == "v1":
		st = State{Status: parts[1], Cwd: parts[2], Command: parts[3]}
	case len(parts) == 5 && parts[0] == "v2":
		st = State{Status: parts[1], Cwd: parts[2], Command: parts[3], Expanded: parts[4]}
	default:
		return State{}, false
	}
	if st.Command == "" {
		return State{}, false
	}
	st.Command = capCommand(st.Command)
	st.Expanded = capCommand(st.Expanded)
	return st, true
}

func capCommand(s string) string {
	if len(s) > MaxCommand {
		return s[:MaxCommand] + "\n[...command truncated...]"
	}
	return s
}
