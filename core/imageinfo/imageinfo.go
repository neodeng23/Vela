// Package imageinfo reads intrinsic image dimensions without external helpers.
package imageinfo

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
)

var ErrUnsupported = errors.New("imageinfo: unsupported image format")

// Dimensions returns the pixel width and height of encoded image bytes
// (JPEG, PNG, GIF, WebP).
func Dimensions(data []byte) (int, int, error) {
	if len(data) == 0 {
		return 0, 0, ErrUnsupported
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
		return cfg.Width, cfg.Height, nil
	}
	if w, h, ok := webpDimensions(data); ok {
		return w, h, nil
	}
	return 0, 0, ErrUnsupported
}

// FromFile reads the image header from disk and returns its dimensions.
func FromFile(path string) (int, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	if cfg, _, err := image.DecodeConfig(f); err == nil && cfg.Width > 0 && cfg.Height > 0 {
		return cfg.Width, cfg.Height, nil
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, 0, err
	}
	head := make([]byte, 64<<10)
	n, _ := io.ReadFull(f, head)
	if w, h, ok := webpDimensions(head[:n]); ok {
		return w, h, nil
	}
	return 0, 0, ErrUnsupported
}

// webpDimensions parses the RIFF container header for VP8X / VP8 / VP8L.
func webpDimensions(b []byte) (int, int, bool) {
	if len(b) < 30 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return 0, 0, false
	}
	chunk := string(b[12:16])
	p := b[20:]
	switch chunk {
	case "VP8X":
		if len(p) < 10 {
			return 0, 0, false
		}
		w := (int(p[4]) | int(p[5])<<8 | int(p[6])<<16) + 1
		h := (int(p[7]) | int(p[8])<<8 | int(p[9])<<16) + 1
		return w, h, true
	case "VP8L":
		if len(p) < 5 || p[0] != 0x2f {
			return 0, 0, false
		}
		bits := binary.LittleEndian.Uint32(p[1:5])
		return int(bits&0x3fff) + 1, int((bits>>14)&0x3fff) + 1, true
	case "VP8 ":
		if len(p) < 10 {
			return 0, 0, false
		}
		if p[3] != 0x9d || p[4] != 0x01 || p[5] != 0x2a {
			return 0, 0, false
		}
		w := int(binary.LittleEndian.Uint16(p[6:8]) & 0x3fff)
		h := int(binary.LittleEndian.Uint16(p[8:10]) & 0x3fff)
		return w, h, w > 0 && h > 0
	}
	return 0, 0, false
}
