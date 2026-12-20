package main

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// getTextArgs asks kitty for the most recent command output that wasn't empty
// in the window hey runs in. last_cmd_output would be hey's own (still empty)
// output when hey is typed at the prompt; last_non_empty_output skips it.
var getTextArgs = []string{"@", "get-text", "--self", "--extent", "last_non_empty_output"}

// textRunner runs a program and returns its stdout and stderr.
type textRunner func(ctx context.Context, name string, args ...string) (stdout, stderr []byte, err error)

// screenOutput reads the last command's output from kitty for the typed form
// (`hey why did that fail` at the prompt). It runs only
// `kitten @ get-text --self --extent last_non_empty_output` (or `kitty @ …`
// when kitten is missing), with fixed arguments. It must run before hey prints
// anything, or hey's own output becomes the most recent non-empty one.
func screenOutput(ctx context.Context, lookPath func(string) (string, error), run textRunner) (string, error) {
	bin, err := lookPath("kitten")
	if err != nil {
		if bin, err = lookPath("kitty"); err != nil {
			return "", errors.New("neither kitten nor kitty is on PATH")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, errOut, err := run(ctx, bin, getTextArgs...)
	if err != nil {
		msg := strings.TrimSpace(string(errOut))
		switch {
		case ctx.Err() != nil:
			msg = "kitty didn't answer (is it asking whether to allow remote control?)"
		case msg == "":
			msg = err.Error()
		}
		msg = strings.TrimPrefix(oneLine(msg, 120), "Error: ")
		return "", errors.New(msg)
	}
	return trimContext(string(out), maxContext), nil
}

func execText(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	return out.Bytes(), errOut.Bytes(), err
}
