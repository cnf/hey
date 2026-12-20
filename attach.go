package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"hey/internal/chat"
	"hey/internal/kittyimg"
)

// maxImage is the size cap for an image attached to a question. The base64
// data URL sent to the endpoint is about a third bigger.
const maxImage = 5 << 20

// fileRef matches @file:PATH in a question, the typed form of -i.
var fileRef = regexp.MustCompile(`(?:^|\s)@file:(\S+)`)

// imagePaths collects the images to attach: -i values plus any @file:PATH in
// the question text. Those references are removed from the returned question.
// Paths are made absolute so the model sees a usable path (for show_image)
// regardless of hey's working directory.
func imagePaths(flagImages []string, question string) (paths []string, cleaned string) {
	for _, m := range fileRef.FindAllStringSubmatch(question, -1) {
		flagImages = append(flagImages, m[1])
	}
	cleaned = strings.TrimSpace(fileRef.ReplaceAllString(question, " "))
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	for _, p := range flagImages {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		paths = append(paths, p)
	}
	return paths, cleaned
}

// loadImages reads the attached images, checking type and size.
func loadImages(paths []string) ([]chat.Image, error) {
	var imgs []chat.Image
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("attaching %s: %w", p, err)
		}
		if !st.Mode().IsRegular() {
			return nil, fmt.Errorf("attaching %s: not a regular file", p)
		}
		if st.Size() > maxImage {
			return nil, fmt.Errorf("attaching %s: %d KiB is larger than the %d KiB limit", filepath.Base(p), st.Size()/1024, maxImage/1024)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("attaching %s: %w", p, err)
		}
		mt := kittyimg.MIMEType(data)
		if mt == "" {
			return nil, fmt.Errorf("attaching %s: not an image hey recognises (PNG, JPEG, GIF, WebP)", filepath.Base(p))
		}
		imgs = append(imgs, chat.Image{MediaType: mt, Data: data})
	}
	return imgs, nil
}

// imageNote is appended to the question so the model knows what was attached
// and where it is on disk.
func imageNote(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	return "\n\n(Attached image" + plural(len(paths)) + ": " + strings.Join(paths, ", ") + ")"
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
