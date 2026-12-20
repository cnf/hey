package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"hey/internal/manpage"
)

const defaultNotesSection = "um"

// notesSource returns where the user's own man pages live, from HEY_NOTES_DIR
// (e.g. ~/.config/man, holding man<section>/ subdirectories) and
// HEY_NOTES_SECTION (default "um"). nil means notes are off. A bad setting
// turns notes off with a warning rather than stopping hey.
func notesSource(getenv func(string) string) (*manpage.Source, string) {
	dir := strings.TrimSpace(getenv("HEY_NOTES_DIR"))
	if dir == "" {
		return nil, ""
	}
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		if home := getenv("HOME"); home != "" {
			dir = filepath.Join(home, rest)
		}
	}
	section := strings.TrimSpace(getenv("HEY_NOTES_SECTION"))
	if section == "" {
		section = defaultNotesSection
	}
	src := manpage.Source{Dir: filepath.Clean(dir), Section: section}
	if !src.Valid() {
		return nil, fmt.Sprintf("ignoring notes: HEY_NOTES_DIR must be an absolute path and HEY_NOTES_SECTION letters/digits (got %q, %q)", dir, section)
	}
	return &src, ""
}
