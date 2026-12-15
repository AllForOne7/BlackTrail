package files

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func encode(t *testing.T, kind string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	img.Set(1, 1, color.RGBA{R: 255, A: 255})
	var b bytes.Buffer
	var err error
	switch kind {
	case PNG:
		err = png.Encode(&b, img)
	case JPEG:
		err = jpeg.Encode(&b, img, nil)
	case GIF:
		err = gif.Encode(&b, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestDetectImageByContent(t *testing.T) {
	for _, kind := range []string{PNG, JPEG, GIF} {
		if got := DetectImage(encode(t, kind)); got != kind {
			t.Errorf("%s detected as %q", kind, got)
		}
	}
	webp := []byte("RIFF\x10\x00\x00\x00WEBPVP8 \x00\x00\x00\x00")
	if DetectImage(webp) != WebP {
		t.Error("webp")
	}
	for name, data := range map[string][]byte{
		"svg":     []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"html":    []byte("<html><script>alert(1)</script>"),
		"empty":   nil,
		"riff":    []byte("RIFF\x10\x00\x00\x00WAVEfmt \x00\x00\x00\x00"),
		"zip":     []byte("PK\x03\x04"),
		"text":    []byte("GIF is not a gif"),
		"shortpn": []byte("\x89PNG"),
	} {
		if DetectImage(data) != "" {
			t.Errorf("%s must not pass", name)
		}
	}
}

func TestSaveImageKeepsOnlyRealPictures(t *testing.T) {
	root := t.TempDir()
	d := New(root)
	for _, kind := range []string{PNG, JPEG, GIF} {
		key, size, got, err := d.SaveImage(bytes.NewReader(encode(t, kind)), 1<<20)
		if err != nil || got != kind || size == 0 || !ValidKey(key) {
			t.Fatalf("%s: %q %d %q %v", kind, key, size, got, err)
		}
	}
	count := func() int { e, _ := os.ReadDir(filepath.Join(root, "files")); return len(e) }
	before := count()

	// A script with a picture's name, a truncated picture, a lie about the type and too much: none is kept.
	truncated := encode(t, PNG)[:20]
	for name, data := range map[string][]byte{
		"svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), "truncated": truncated, "html": []byte("<script>alert(1)</script>"),
	} {
		if _, _, _, err := d.SaveImage(bytes.NewReader(data), 1<<20); !errors.Is(err, ErrNotImage) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, _, err := d.SaveImage(bytes.NewReader(encode(t, PNG)), 10); !errors.Is(err, ErrTooLarge) {
		t.Errorf("too large: %v", err)
	}
	if count() != before {
		t.Errorf("refused data left files behind: %d -> %d", before, count())
	}
}

func TestCheckImageRefusesAHugeCanvas(t *testing.T) {
	// A valid PNG header that claims 100000 x 100000 pixels.
	var b bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 2, 2))
	_ = png.Encode(&b, img)
	data := b.Bytes()
	copy(data[16:20], []byte{0x00, 0x01, 0x86, 0xa0}) // width 100000
	copy(data[20:24], []byte{0x00, 0x01, 0x86, 0xa0}) // height 100000
	if _, err := CheckImage(bytes.NewReader(data)); !errors.Is(err, ErrNotImage) {
		t.Errorf("a huge canvas: %v", err)
	}
	if !strings.HasPrefix(string(data), "\x89PNG") {
		t.Fatal("fixture")
	}
}
