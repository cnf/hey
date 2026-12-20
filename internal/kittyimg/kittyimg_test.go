package kittyimg

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func pngBytes(n int) []byte {
	b := append([]byte{}, pngMagic...)
	return append(b, bytes.Repeat([]byte("x"), n)...)
}

func writeFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

var escRe = regexp.MustCompile("\x1b_G([^;]*);([^\x1b]*)\x1b\\\\")

// TestDisplayChunks decodes what Display writes and checks the protocol shape:
// first chunk carries a=T,f=100,q=2 (and c/r if given), every chunk's payload
// is valid base64 of at most 4096 chars, m=1 except the last, and the decoded
// bytes equal the file.
func TestDisplayChunks(t *testing.T) {
	data := pngBytes(10 * 1024) // ~13.6k base64 chars -> 4 chunks
	path := writeFile(t, "shot.png", data)
	var buf bytes.Buffer
	if err := Display(&buf, path, Params{Cols: 40}); err != nil {
		t.Fatal(err)
	}
	ms := escRe.FindAllStringSubmatch(buf.String(), -1)
	if len(ms) < 4 {
		t.Fatalf("got %d chunks", len(ms))
	}
	var enc strings.Builder
	for i, m := range ms {
		meta, payload := m[1], m[2]
		if len(payload) > 4096 {
			t.Fatalf("chunk %d payload %d chars > 4096", i, len(payload))
		}
		if i == 0 {
			for _, want := range []string{"a=T", "f=100", "q=2", "c=40"} {
				if !strings.Contains(meta, want) {
					t.Errorf("first chunk meta %q lacks %q", meta, want)
				}
			}
		}
		last := i == len(ms)-1
		wantMeta := !last
		if last {
			wantMeta = false
		}
		gotMore := strings.Contains(meta, "m=1")
		if gotMore != wantMeta {
			t.Errorf("chunk %d meta %q: wrong more flag (last=%v)", i, meta, last)
		}
		enc.WriteString(payload)
	}
	dec, err := base64.StdEncoding.DecodeString(enc.String())
	if err != nil || !bytes.Equal(dec, data) {
		t.Fatalf("decoded image differs from the file (err %v, %d vs %d bytes)", err, len(dec), len(data))
	}
}

func TestDisplayRejects(t *testing.T) {
	var buf bytes.Buffer
	if err := Display(&buf, writeFile(t, "a.jpg", append([]byte{0xFF, 0xD8, 0xFF}, bytes.Repeat([]byte{1}, 10)...)), Params{}); err == nil || !strings.Contains(err.Error(), "not a PNG") {
		t.Fatalf("jpeg: %v", err)
	}
	if err := Display(&buf, writeFile(t, "big.png", pngBytes(MaxSize)), Params{}); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("oversize: %v", err)
	}
	if buf.Len() != 0 {
		t.Fatal("rejected images must write nothing to the terminal")
	}
	if err := Display(&buf, filepath.Join(t.TempDir(), "missing.png"), Params{}); err == nil {
		t.Fatal("missing file accepted")
	}
	if err := Display(&buf, t.TempDir(), Params{}); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("directory: %v", err)
	}
}

func TestMIMEType(t *testing.T) {
	for want, data := range map[string][]byte{
		"image/png":  pngBytes(4),
		"image/jpeg": {0xFF, 0xD8, 0xFF, 0xE0},
		"image/gif":  []byte("GIF89a...."),
		"image/webp": []byte("RIFFxxxxWEBPVP8 "),
		"":           []byte("plain text"),
	} {
		if got := MIMEType(data); got != want {
			t.Errorf("MIMEType(%q) = %q, want %q", data, got, want)
		}
	}
}

func TestAdvance(t *testing.T) {
	var buf bytes.Buffer
	if err := Advance(&buf, 12); err != nil || buf.String() != "\r\x1b[12B" {
		t.Fatalf("%q %v", buf.String(), err)
	}
	buf.Reset()
	_ = Advance(&buf, 0)
	if buf.String() != "\r\x1b[1B" {
		t.Fatalf("rows 0: %q", buf.String())
	}
}
