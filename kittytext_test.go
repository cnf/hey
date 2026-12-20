package main

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestScreenOutput(t *testing.T) {
	type call struct {
		name string
		args []string
	}
	var calls []call
	ok := func(_ context.Context, name string, args ...string) ([]byte, []byte, error) {
		calls = append(calls, call{name, args})
		return []byte("\x1b[31merror:\x1b[0m cannot find -lfoo\n\n"), nil, nil
	}
	both := func(n string) (string, error) { return "/bin/" + n, nil }

	got, err := screenOutput(context.Background(), both, ok)
	if err != nil || got != "error: cannot find -lfoo" {
		t.Fatalf("got %q, %v", got, err)
	}
	want := call{"/bin/kitten", []string{"@", "get-text", "--self", "--extent", "last_non_empty_output"}}
	if !reflect.DeepEqual(calls, []call{want}) {
		t.Fatalf("calls %+v, want %+v", calls, want)
	}

	// Older kitty without the kitten binary: kitty @ takes the same arguments.
	calls = nil
	onlyKitty := func(n string) (string, error) {
		if n == "kitty" {
			return "/bin/kitty", nil
		}
		return "", errors.New("not found")
	}
	if _, err := screenOutput(context.Background(), onlyKitty, ok); err != nil || calls[0].name != "/bin/kitty" {
		t.Fatalf("fallback: %+v, %v", calls, err)
	}

	none := func(string) (string, error) { return "", errors.New("not found") }
	if _, err := screenOutput(context.Background(), none, ok); err == nil || !strings.Contains(err.Error(), "neither kitten nor kitty") {
		t.Fatalf("no binary: %v", err)
	}
}

func TestScreenOutputErrors(t *testing.T) {
	both := func(n string) (string, error) { return "/bin/" + n, nil }
	disabled := func(context.Context, string, ...string) ([]byte, []byte, error) {
		return nil, []byte("Error: Remote control is disabled\n"), errors.New("exit status 1")
	}
	if _, err := screenOutput(context.Background(), both, disabled); err == nil || err.Error() != "Remote control is disabled" {
		t.Fatalf("disabled: %v", err)
	}
	silent := func(context.Context, string, ...string) ([]byte, []byte, error) {
		return nil, nil, errors.New("exit status 2")
	}
	if _, err := screenOutput(context.Background(), both, silent); err == nil || err.Error() != "exit status 2" {
		t.Fatalf("silent failure: %v", err)
	}
	hang := func(ctx context.Context, _ string, _ ...string) ([]byte, []byte, error) {
		<-ctx.Done()
		return nil, nil, ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := screenOutput(ctx, both, hang); err == nil || !strings.Contains(err.Error(), "didn't answer") {
		t.Fatalf("hang: %v", err)
	}
}

func TestReadContextReportsPiped(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.WriteString("boom\n")
	_ = w.Close()
	got, piped, err := readContext(r)
	if err != nil || !piped || got != "boom" {
		t.Fatalf("pipe: %q %v %v", got, piped, err)
	}

	// An empty pipe still counts as piped: `true | hey` must not read the screen.
	r2, w2, _ := os.Pipe()
	_ = w2.Close()
	if got, piped, _ := readContext(r2); !piped || got != "" {
		t.Fatalf("empty pipe: %q %v", got, piped)
	}
}

func TestPreambleFromScreen(t *testing.T) {
	tc := terminalContext{captured: "boom", fromScreen: true}
	if !strings.Contains(tc.preamble(), "Most recent command output on screen") {
		t.Fatalf("preamble:\n%s", tc.preamble())
	}
}
