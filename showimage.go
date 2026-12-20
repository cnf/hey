package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"hey/internal/kittyimg"
)

// showImageFunc returns the function the show_image tool uses to display an
// image in the terminal. Only PNG files inside the user's home directory (or
// the directory hey was started in) are shown, up to kittyimg.MaxSize. When
// redacting, the caption is masked first. Kitty is required; elsewhere it
// returns an explanation for the model.
func showImageFunc(redactSecrets bool) func(path, caption string) (string, error) {
	return func(path, caption string) (string, error) {
		if !inKitty(os.Getenv) {
			return "", fmt.Errorf("images can only be shown inside kitty")
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return "", fmt.Errorf("image path: %w", err)
		}
		if !underHome(abs, os.Getenv("HOME")) {
			return "", fmt.Errorf("only images inside your home directory can be shown (got %s)", abs)
		}
		var rows int
		if caption != "" {
			if redactSecrets {
				caption, _ = redact(caption)
			}
			dimLine(os.Stdout, oneLine(caption, 100))
		}
		// Display then advance the cursor past the image so the text after it
		// does not overlap. Show it 40 columns wide; height follows the aspect.
		if err := kittyimg.Display(os.Stdout, abs, kittyimg.Params{Cols: 40}); err != nil {
			return "", err
		}
		dimLine(os.Stdout, "showing "+filepath.Base(abs))
		rows = 12 // a 40-column image is at most about this many rows; fallback below
		if r := estimateRows(abs); r > 0 {
			rows = r
		}
		if err := kittyimg.Advance(os.Stdout, rows); err != nil {
			return "", err
		}
		return "Shown to the user: " + filepath.Base(abs) + " (40 columns wide).", nil
	}
}

// inKitty reports whether hey is in a kitty window (or under a kitty-launched
// overlay), where the graphics protocol is available.
func inKitty(getenv func(string) string) bool {
	return getenv("KITTY_WINDOW_ID") != "" || getenv("KITTY_PID") != ""
}

// underHome reports whether path is inside home (or is relative to it).
func underHome(path, home string) bool {
	if home == "" {
		return false
	}
	rel, err := filepath.Rel(home, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// estimateRows guesses how many terminal rows a 40-column-wide image takes,
// from the PNG's pixel height and width (the IHDR chunk). 0 when unknown.
func estimateRows(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer func() { _ = f.Close() }()
	hdr := make([]byte, 24)
	if _, err := f.Read(hdr); err != nil || len(hdr) < 24 {
		return 0
	}
	// PNG: 8-byte signature, then length(4) "IHDR"(4) width(4) height(4).
	if string(hdr[12:16]) != "IHDR" {
		return 0
	}
	w := int(hdr[16])<<24 | int(hdr[17])<<16 | int(hdr[18])<<8 | int(hdr[19])
	h := int(hdr[20])<<24 | int(hdr[21])<<16 | int(hdr[22])<<8 | int(hdr[23])
	if w <= 0 || h <= 0 {
		return 0
	}
	// 40-cell wide image, ~2:1 cell aspect: rows = 40 * (h/w) / 2.
	rows := int(float64(40) * float64(h) / float64(w) / 2.0)
	if rows < 1 {
		rows = 1
	}
	if rows > 40 {
		rows = 40
	}
	return rows
}
