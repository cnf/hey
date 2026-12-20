// Package kittyimg shows an image in a kitty terminal using the kitty graphics
// protocol. It only reads the given file and writes escape sequences to the
// writer; it never sends the image anywhere.
package kittyimg

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// MaxSize caps the image file size (5 MiB): big enough for a screenshot or
// diagram, small enough not to flood the terminal.
const MaxSize = 5 << 20

// Supported image types, by magic bytes. kitty only decodes PNG directly (f=100);
// other formats are rejected with a hint to convert.
var pngMagic = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// Params describe how the image is shown.
type Params struct {
	Cols int // display width in terminal cells; 0 uses Rows or the image's own size
	Rows int // display height in terminal cells; 0 computes from aspect ratio
}

// Display writes the graphics escape sequences for the PNG at path to w. It
// checks the file is a PNG no bigger than MaxSize, then streams it in base64
// chunks of at most 4096 characters (the protocol's chunk limit). q=2 keeps
// kitty from writing a reply that would end up in the conversation.
func Display(w io.Writer, path string, p Params) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("opening image: %w", err)
	}
	defer func() { _ = f.Close() }()

	st, err := f.Stat()
	if err != nil {
		return fmt.Errorf("image %s: %w", path, err)
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("image %s is not a regular file", path)
	}
	if st.Size() > MaxSize {
		return fmt.Errorf("image %s is %d KiB, larger than the %d KiB limit", filepath.Base(path), st.Size()/1024, MaxSize/1024)
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxSize+1))
	if err != nil {
		return fmt.Errorf("reading image: %w", err)
	}
	if len(data) < len(pngMagic) || string(data[:len(pngMagic)]) != string(pngMagic) {
		return fmt.Errorf("%s is not a PNG image; only PNG can be shown in kitty this way (convert it with: magick in.png out.png)", filepath.Base(path))
	}

	meta := "a=T,f=100,q=2"
	if p.Cols > 0 {
		meta += fmt.Sprintf(",c=%d", p.Cols)
	}
	if p.Rows > 0 {
		meta += fmt.Sprintf(",r=%d", p.Rows)
	}
	enc := base64.StdEncoding.EncodeToString(data)
	const chunk = 4096 // kitty's limit on the base64 payload per escape code
	for off := 0; off < len(enc); off += chunk {
		end := min(off+chunk, len(enc))
		more := 0
		if end < len(enc) {
			more = 1
		}
		head := meta
		if off > 0 {
			head = "" // only the first chunk carries the control data
		}
		// APC: ESC _ G <control>; <payload> ESC \
		if _, err := fmt.Fprintf(w, "\x1b_G%s,m=%d;%s\x1b\\", head, more, enc[off:end]); err != nil {
			return err
		}
	}
	return nil
}

// Advance moves the cursor past an image shown with the given params, so the
// text that follows does not overlap it. kitty places the image starting at the
// cursor and, with C=1 (set by the caller in Params if needed), leaves the
// cursor alone; here we move it ourselves: down by Rows lines (or one when
// unknown) and back to column 1.
func Advance(w io.Writer, rows int) error {
	if rows < 1 {
		rows = 1
	}
	_, err := fmt.Fprintf(w, "\r\x1b[%dB", rows)
	return err
}

// IsPNG reports whether data starts with the PNG signature.
func IsPNG(data []byte) bool {
	return len(data) >= len(pngMagic) && string(data[:len(pngMagic)]) == string(pngMagic)
}

// ErrUnsupported is returned for formats kitty cannot decode directly.
var ErrUnsupported = errors.New("unsupported image format: only PNG is supported")

// MIMEType returns the MIME type for image data, by magic bytes, or "".
func MIMEType(data []byte) string {
	switch {
	case IsPNG(data):
		return "image/png"
	case len(data) > 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "image/jpeg"
	case strings.HasPrefix(string(data), "GIF87a") || strings.HasPrefix(string(data), "GIF89a"):
		return "image/gif"
	case len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}
