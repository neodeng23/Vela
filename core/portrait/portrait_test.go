package portrait

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"testing"
)

func TestCascadeUnpacks(t *testing.T) {
	if classifier == nil {
		t.Fatal("facefinder cascade did not unpack")
	}
}

func TestCropBoxWithFace(t *testing.T) {
	// 900x1350 portrait with a face box measured by macOS Vision on a real
	// babepedia portrait (x/y from the top-left, w/h in pixels).
	face := &faceBox{x: 0.354 * 900, y: 0.325 * 1350, w: 0.1809 * 900, h: 0.1206 * 1350}
	x0, y0, side := cropBox(900, 1350, face)
	wantSide := int(math.Round(0.1809 * 900 * 2.6))
	if side != wantSide {
		t.Fatalf("side = %d want %d", side, wantSide)
	}
	cx := face.x + face.w/2
	cy := face.y + face.h*0.42
	if float64(x0)+float64(side)/2 < cx-1 || float64(x0)+float64(side)/2 > cx+1 {
		t.Fatalf("crop centre x %.1f != face centre %.1f", float64(x0)+float64(side)/2, cx)
	}
	if float64(y0)+float64(side)/2 < cy-1 || float64(y0)+float64(side)/2 > cy+1 {
		t.Fatalf("crop centre y %.1f != face centre %.1f", float64(y0)+float64(side)/2, cy)
	}
	if x0 < 0 || y0 < 0 || x0+side > 900 || y0+side > 1350 {
		t.Fatalf("crop out of bounds: %d,%d %d", x0, y0, side)
	}
}

func TestCropHeadSquareNoFaceFallsBackToTopCentre(t *testing.T) {
	// A flat gradient has no face: the crop is the top-centre square.
	img := image.NewRGBA(image.Rect(0, 0, 300, 450))
	for y := 0; y < 450; y++ {
		for x := 0; x < 300; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(y % 256), G: uint8(x % 256), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	out, err := CropHeadSquare(buf.Bytes(), 0)
	if err != nil {
		t.Fatalf("CropHeadSquare: %v", err)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode output: %v", err)
	}
	if b := decoded.Bounds(); b.Dx() != DefaultSize || b.Dy() != DefaultSize {
		t.Fatalf("output size = %dx%d", b.Dx(), b.Dy())
	}
	// The top rows of a gradient are dark red-ish; a centre crop would differ.
	r, _, _, _ := decoded.At(DefaultSize/2, 10).RGBA()
	if r>>8 > 60 {
		t.Fatalf("top-centre crop expected dark top rows, got r=%d", r>>8)
	}
}
