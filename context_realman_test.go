package main

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"hey/internal/manpage"
	"hey/internal/shellstate"
)

// TestGatherContextRealMan goes through the real man for a page every system
// with man-db has (man itself), via an alias-style expanded line.
func TestGatherContextRealMan(t *testing.T) {
	if _, err := exec.LookPath("man"); err != nil {
		t.Skip("man not installed")
	}
	if err := exec.Command("man", "-w", "man").Run(); err != nil {
		t.Skip("no man page for man on this system")
	}
	last := &shellstate.State{Command: "m -k foo", Expanded: "sudo -E man -k foo", Status: "16"}
	tc := gatherContext(context.Background(), last, "", manpage.ExecMan)
	if tc.page == nil || tc.page.Name != "man" {
		t.Fatalf("page = %+v, noPage = %v", tc.page, tc.noPage)
	}
	pre := tc.preamble()
	if !strings.Contains(pre, `<manpage name="man"`) || !strings.Contains(pre, "NAME") {
		t.Fatalf("preamble:\n%.400s", pre)
	}
	if strings.ContainsAny(pre, "\b\x1b") {
		t.Fatal("formatting codes left in the man text")
	}
}
