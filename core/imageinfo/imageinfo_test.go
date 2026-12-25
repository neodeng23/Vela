package imageinfo

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestDimensionsJPEGAndPNG(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 96))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var jb, pb bytes.Buffer
	if err := jpeg.Encode(&jb, img, nil); err != nil {
		t.Fatal(err)
	}
	if w, h, err := Dimensions(jb.Bytes()); err != nil || w != 64 || h != 96 {
		t.Fatalf("jpeg dims = %d x %d err=%v", w, h, err)
	}
	if err := png.Encode(&pb, img); err != nil {
		t.Fatal(err)
	}
	if w, h, err := Dimensions(pb.Bytes()); err != nil || w != 64 || h != 96 {
		t.Fatalf("png dims = %d x %d err=%v", w, h, err)
	}
	if _, _, err := Dimensions([]byte("not an image")); err == nil {
		t.Fatal("expected unsupported error")
	}
}
