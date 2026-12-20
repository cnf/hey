package main

import (
	"bytes"
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hey/internal/chat"
)

func pngFile(t *testing.T, dir, name string) string {
	t.Helper()
	data := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, bytes.Repeat([]byte{7}, 64)...)
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestImagePaths(t *testing.T) {
	dir := t.TempDir()
	a := pngFile(t, dir, "a.png")
	b := pngFile(t, dir, "b.png")

	paths, q := imagePaths([]string{a}, "what is in @file:"+b+" here?")
	if len(paths) != 2 || paths[0] != a || paths[1] != b {
		t.Fatalf("paths %v", paths)
	}
	if q != "what is in here?" {
		t.Fatalf("cleaned question %q", q)
	}
	// A path without @file: is left alone.
	if paths, q := imagePaths(nil, "look at "+a); len(paths) != 0 || q != "look at "+a {
		t.Fatalf("untouched: %v %q", paths, q)
	}
	// @file: at the start counts too.
	if paths, q := imagePaths(nil, "@file:"+a+" explain"); len(paths) != 1 || q != "explain" {
		t.Fatalf("leading: %v %q", paths, q)
	}
}

func TestLoadImages(t *testing.T) {
	dir := t.TempDir()
	png := pngFile(t, dir, "ok.png")
	if imgs, err := loadImages([]string{png}); err != nil || len(imgs) != 1 || imgs[0].MediaType != "image/png" {
		t.Fatalf("png: %+v %v", imgs, err)
	}
	jpg := filepath.Join(dir, "x.jpg")
	_ = os.WriteFile(jpg, append([]byte{0xFF, 0xD8, 0xFF}, bytes.Repeat([]byte{1}, 20)...), 0o600)
	if imgs, err := loadImages([]string{jpg}); err != nil || imgs[0].MediaType != "image/jpeg" {
		t.Fatalf("jpeg: %+v %v", imgs, err)
	}
	txt := filepath.Join(dir, "x.txt")
	_ = os.WriteFile(txt, []byte("hello"), 0o600)
	if _, err := loadImages([]string{txt}); err == nil || !strings.Contains(err.Error(), "not an image") {
		t.Fatalf("text: %v", err)
	}
	if _, err := loadImages([]string{filepath.Join(dir, "missing.png")}); err == nil {
		t.Fatal("missing file accepted")
	}
}

func TestImageNote(t *testing.T) {
	if imageNote(nil) != "" {
		t.Fatal("no images should add no note")
	}
	if got := imageNote([]string{"/a.png"}); !strings.Contains(got, "Attached image: /a.png") {
		t.Fatalf("got %q", got)
	}
	if got := imageNote([]string{"/a.png", "/b.png"}); !strings.Contains(got, "Attached images: /a.png, /b.png") {
		t.Fatalf("got %q", got)
	}
}

// TestConverseSendsImageParts: the first message carries the image as an
// OpenAI vision content array; the follow-up does not, and the model sees the
// note saying where the file is.
func TestConverseSendsImageParts(t *testing.T) {
	model := &scriptedModel{t: t, script: [][]string{{servedBy("m", "seen")}, {servedBy("m", "again")}}}
	srv := httptest.NewServer(model)
	defer srv.Close()
	var out, errOut strings.Builder
	imgs := []chat.Image{{MediaType: "image/png", Data: []byte{0x89, 'P', 'N', 'G', 1, 2, 3}}}
	err := converse(&chat.Client{URL: srv.URL}, nil, "ctx", "what is this?", "\n\n(Attached image: /x/a.png)", imgs, strings.NewReader("and now?\nexit\n"), &out, &errOut, options{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The first user message on the wire is a content-parts array carrying the
	// image as a data URL and the text as a text part.
	first := string(model.requests[0].Raw[1])
	for _, want := range []string{`"type":"image_url"`, `"url":"data:image/png;base64,`, `"type":"text"`, "what is this?", "/x/a.png"} {
		if !strings.Contains(first, want) {
			t.Errorf("wire message lacks %q:\n%s", want, first)
		}
	}
	// The follow-up is a plain string with no image parts.
	rawSecond := model.requests[1].Raw
	second := string(rawSecond[len(rawSecond)-1]) // the follow-up user turn is last
	if strings.Contains(second, "image_url") || !strings.Contains(second, "and now?") {
		t.Fatalf("follow-up carried images or lost text: %s", second)
	}
}

// TestShowImageTool: offered only when the toolbox can show images, shows via
// the callback, and reports errors to the model as text.
func TestShowImageTool(t *testing.T) {
	tb := newToolbox(nil, nil, &strings.Builder{})
	if len(tb.tools()) != 1 {
		t.Fatalf("without images: %d tools", len(tb.tools()))
	}
	var shown, caption string
	tb.showImage = func(path, cap string) (string, error) {
		shown, caption = path, cap
		return "Shown to the user: plot.png", nil
	}
	if len(tb.tools()) != 2 || tb.tools()[1].Function.Name != "show_image" {
		t.Fatalf("tools: %+v", tb.tools())
	}
	call := func(args string) string {
		return tb.call(context.Background(), chat.ToolCall{Function: chat.FunctionCall{Name: "show_image", Arguments: args}})
	}
	got := call(`{"path":"/tmp/plot.png","caption":"the curve"}`)
	if shown != "/tmp/plot.png" || caption != "the curve" || !strings.Contains(got, "Shown to the user") {
		t.Fatalf("got %q, shown %q, caption %q", got, shown, caption)
	}
	// ~/ expands.
	_ = call(`{"path":"~/p.png"}`)
	if shown != filepath.Join(os.Getenv("HOME"), "p.png") {
		t.Fatalf("tilde: %q", shown)
	}
	if got := call(`not json`); !strings.Contains(got, "arguments must be JSON") {
		t.Fatalf("bad json: %q", got)
	}
	if got := call(`{"path":""}`); !strings.Contains(got, "path is required") {
		t.Fatalf("empty path: %q", got)
	}
	// Not offered: an invented call is refused without showing anything.
	plain := newToolbox(nil, nil, &strings.Builder{})
	if got := plain.call(context.Background(), chat.ToolCall{Function: chat.FunctionCall{Name: "show_image", Arguments: `{"path":"/x.png"}`}}); !strings.Contains(got, "can't be shown") {
		t.Fatalf("unoffered tool: %q", got)
	}
}

// TestShowImageOutsideKitty: the real callback refuses when not in kitty and
// keeps to the home directory when it is.
func TestShowImageOutsideKitty(t *testing.T) {
	t.Setenv("KITTY_WINDOW_ID", "")
	t.Setenv("KITTY_PID", "")
	if _, err := showImageFunc(false)("/x.png", ""); err == nil || !strings.Contains(err.Error(), "inside kitty") {
		t.Fatalf("outside kitty: %v", err)
	}
	if underHome("/etc/passwd", "/home/u") || underHome("/home/u/../../etc/passwd", "/home/u") || !underHome("/home/u/a.png", "/home/u") {
		t.Fatal("underHome check")
	}
}
