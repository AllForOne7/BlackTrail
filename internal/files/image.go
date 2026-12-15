package files

import (
	"bytes"
	"errors"
	"image"
	_ "image/gif" // registers the decoder that DecodeConfig uses
	_ "image/jpeg"
	_ "image/png"
	"io"
)

// ErrNotImage is returned for data that is not a picture of an allowed kind.
var ErrNotImage = errors.New("not an allowed image")

// MaxPixels bounds the size of a picture in pixels. A small file can claim a
// huge canvas, which costs a browser a great deal of memory to draw.
const MaxPixels = 50_000_000

// Image types that may be stored. SVG is not among them: it is a document that
// can carry scripts.
const (
	PNG  = "image/png"
	JPEG = "image/jpeg"
	GIF  = "image/gif"
	WebP = "image/webp"
)

// DetectImage names the type of a picture by its first bytes, never by what the
// sender calls it. It returns "" for anything that is not an allowed kind.
func DetectImage(head []byte) string {
	switch {
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")):
		return PNG
	case bytes.HasPrefix(head, []byte("\xff\xd8\xff")):
		return JPEG
	case bytes.HasPrefix(head, []byte("GIF87a")), bytes.HasPrefix(head, []byte("GIF89a")):
		return GIF
	case len(head) >= 16 && bytes.Equal(head[0:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP")) &&
		(bytes.Equal(head[12:16], []byte("VP8 ")) || bytes.Equal(head[12:16], []byte("VP8L")) || bytes.Equal(head[12:16], []byte("VP8X"))):
		return WebP
	}
	return ""
}

// CheckImage reads the start of a stored picture and returns its type. For
// PNG, JPEG and GIF the header must also parse and the canvas must be of a
// sane size; for WebP the container header is all that is checked, because the
// standard library cannot read it.
func CheckImage(r io.ReadSeeker) (string, error) {
	head := make([]byte, 32)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", ErrNotImage
	}
	kind := DetectImage(head[:n])
	if kind == "" {
		return "", ErrNotImage
	}
	if kind == WebP {
		return kind, nil
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	cfg, _, err := image.DecodeConfig(r)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > MaxPixels {
		return "", ErrNotImage
	}
	return kind, nil
}

// SaveImage stores a picture like Save, but keeps it only if it really is a
// picture of an allowed kind; otherwise nothing is left on disk.
func (d *Dir) SaveImage(r io.Reader, max int64) (key string, size int64, kind string, err error) {
	key, size, err = d.Save(r, max)
	if err != nil {
		return "", 0, "", err
	}
	f, _, err := d.Open(key)
	if err != nil {
		_ = d.Remove(key)
		return "", 0, "", err
	}
	kind, err = CheckImage(f)
	_ = f.Close()
	if err != nil {
		_ = d.Remove(key)
		return "", 0, "", err
	}
	return key, size, kind, nil
}
