// Package portrait crops a scraped performer portrait down to a
// head-and-shoulders square avatar: it locates the largest face with the pure
// Go pigo cascade (no cgo, so the Mac server and the Windows standalone
// server run the same code) and cuts a square around it. When no face is
// found it falls back to a top-center square — babepedia portraits are studio
// shots with the head at the top centre.
package portrait

import (
	"bytes"
	_ "embed"
	"errors"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"math"

	pigo "github.com/esimov/pigo/core"
)

//go:embed facefinder.bin
var facefinderCascade []byte

// DefaultSize is the edge length of the square avatar written back.
const DefaultSize = 400

var classifier = func() *pigo.Pigo {
	pg, err := pigo.NewPigo().Unpack(facefinderCascade)
	if err != nil {
		return nil
	}
	return pg
}()

// faceBox is a detected face rectangle in source-image pixels.
type faceBox struct {
	x, y, w, h float64
}

// CropHeadSquare decodes data (JPEG/PNG/GIF), crops a head-centred square and
// re-encodes it as a JPEG of outSize x outSize (DefaultSize when <= 0).
func CropHeadSquare(data []byte, outSize int) ([]byte, error) {
	if outSize <= 0 {
		outSize = DefaultSize
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return nil, errors.New("portrait: empty image")
	}
	x0, y0, side := cropBox(w, h, detectFace(img))
	out := resizeSquare(img, x0, y0, side, outSize)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 90}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// detectFace runs the cascade on a grayscale copy scaled down to maxDim and
// returns the largest face in source-image pixels (nil when none is found).
func detectFace(img image.Image) *faceBox {
	if classifier == nil {
		return nil
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	scale := 1.0
	const maxDim = 480
	if m := maxInt(w, h); m > maxDim {
		scale = float64(maxDim) / float64(m)
	}
	dw := int(math.Round(float64(w) * scale))
	dh := int(math.Round(float64(h) * scale))
	if dw < 20 || dh < 20 {
		return nil
	}
	pix := make([]uint8, dw*dh)
	for y := 0; y < dh; y++ {
		sy := b.Min.Y + int(float64(y)/scale)
		if sy >= b.Max.Y {
			sy = b.Max.Y - 1
		}
		for x := 0; x < dw; x++ {
			sx := b.Min.X + int(float64(x)/scale)
			if sx >= b.Max.X {
				sx = b.Max.X - 1
			}
			r, g, bl, _ := img.At(sx, sy).RGBA()
			pix[y*dw+x] = uint8((299*r + 587*g + 114*bl) / 1000 >> 8)
		}
	}
	params := pigo.CascadeParams{
		MinSize:     20,
		MaxSize:     minInt(dw, dh),
		ShiftFactor: 0.1,
		ScaleFactor: 1.1,
		ImageParams: pigo.ImageParams{Pixels: pix, Rows: dh, Cols: dw, Dim: dw},
	}
	dets := classifier.RunCascade(params, 0.0)
	dets = classifier.ClusterDetections(dets, 0.2)
	if len(dets) == 0 {
		return nil
	}
	// Confidence (Q), not size: a portrait has one main face and a big
	// low-confidence blob (a torso / handbag) is a false positive.
	best := dets[0]
	for _, d := range dets[1:] {
		if d.Q > best.Q {
			best = d
		}
	}
	if best.Q < 5 {
		return nil
	}
	s := float64(best.Scale) / scale
	return &faceBox{
		x: float64(best.Col)/scale - s/2,
		y: float64(best.Row)/scale - s/2,
		w: s,
		h: s,
	}
}

// cropBox returns the square crop (top-left + side) in source pixels: a
// square around the face (2.6× the face size, centred slightly above the
// face centre so the head sits in the upper middle) or, without a face, a
// top-centre square.
func cropBox(w, h int, face *faceBox) (x0, y0, side int) {
	if face == nil || face.w <= 0 || face.h <= 0 {
		side = int(math.Round(float64(minInt(w, h)) * 0.55))
		x0 = (w - side) / 2
		y0 = int(math.Round(float64(h) * 0.06))
	} else {
		side = int(math.Round(math.Max(face.w, face.h) * 2.6))
		cx := face.x + face.w/2
		cy := face.y + face.h*0.42
		x0 = int(math.Round(cx - float64(side)/2))
		y0 = int(math.Round(cy - float64(side)/2))
	}
	if side > w {
		side = w
	}
	if side > h {
		side = h
	}
	if side < 1 {
		side = 1
	}
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x0+side > w {
		x0 = w - side
	}
	if y0+side > h {
		y0 = h - side
	}
	return x0, y0, side
}

// resizeSquare copies the square crop to an out×out RGBA image with bilinear
// sampling.
func resizeSquare(src image.Image, x0, y0, side, out int) *image.RGBA {
	crop := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.Draw(crop, crop.Bounds(), src, image.Point{X: src.Bounds().Min.X + x0, Y: src.Bounds().Min.Y + y0}, draw.Src)
	dst := image.NewRGBA(image.Rect(0, 0, out, out))
	scale := float64(side) / float64(out)
	for dy := 0; dy < out; dy++ {
		sy := (float64(dy)+0.5)*scale - 0.5
		y0i := int(math.Floor(sy))
		fy := sy - float64(y0i)
		if y0i < 0 {
			y0i, fy = 0, 0
		}
		y1i := minInt(y0i+1, side-1)
		for dx := 0; dx < out; dx++ {
			sx := (float64(dx)+0.5)*scale - 0.5
			x0i := int(math.Floor(sx))
			fx := sx - float64(x0i)
			if x0i < 0 {
				x0i, fx = 0, 0
			}
			x1i := minInt(x0i+1, side-1)
			p00 := crop.RGBAAt(x0i, y0i)
			p10 := crop.RGBAAt(x1i, y0i)
			p01 := crop.RGBAAt(x0i, y1i)
			p11 := crop.RGBAAt(x1i, y1i)
			w00 := (1 - fx) * (1 - fy)
			w10 := fx * (1 - fy)
			w01 := (1 - fx) * fy
			w11 := fx * fy
			r := uint8(float64(p00.R)*w00 + float64(p10.R)*w10 + float64(p01.R)*w01 + float64(p11.R)*w11 + 0.5)
			g := uint8(float64(p00.G)*w00 + float64(p10.G)*w10 + float64(p01.G)*w01 + float64(p11.G)*w11 + 0.5)
			b := uint8(float64(p00.B)*w00 + float64(p10.B)*w10 + float64(p01.B)*w01 + float64(p11.B)*w11 + 0.5)
			dst.SetRGBA(dx, dy, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	return dst
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
