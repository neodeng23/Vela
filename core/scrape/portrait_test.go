package scrape

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/neodeng23/Vela/core/imageinfo"
	"github.com/neodeng23/Vela/core/model"
)

// A babepedia portrait is a full-length glamour shot: installing it as an
// avatar must crop it to a head-and-shoulders square (400x400), while a
// source without the head-crop flag stores the photo as-is.
func TestInstallPersonPortraitHeadCropsOnlyWhenFlagged(t *testing.T) {
	ctx := context.Background()
	db, q, err := model.Open(filepath.Join(t.TempDir(), "vela.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	dataDir := t.TempDir()

	// 300x450 portrait-like image (no face: the fallback crop applies).
	img := image.NewRGBA(image.Rect(0, 0, 300, 450))
	for y := 0; y < 450; y++ {
		for x := 0; x < 300; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 90, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBuf.Bytes())
	}))
	defer srv.Close()

	svc := &Service{Q: q, DB: db, DataDir: dataDir, HTTP: http.DefaultClient}
	res, err := q.CreatePerson(ctx, model.CreatePersonParams{
		Name: "Alex Chance", NormalizedName: "alex chance", Kind: "person",
		Category: "western_adult", UpdatedAt: model.Now(), CreatedAt: model.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := res.LastInsertId()

	ok, err := svc.installPersonPortrait(ctx, pid, srv.URL+"/pics/a.png", "scrape:babepedia", true)
	if err != nil || !ok {
		t.Fatalf("installPersonPortrait(crop) = %v err=%v", ok, err)
	}
	p, err := q.GetPersonRaw(ctx, pid)
	if err != nil || !p.ImageOverrideID.Valid {
		t.Fatalf("person avatar not set: %+v err=%v", p, err)
	}
	imgRow, err := q.GetImage(ctx, p.ImageOverrideID.Int64)
	if err != nil {
		t.Fatal(err)
	}
	if imgRow.Width.Int64 != 400 || imgRow.Height.Int64 != 400 {
		t.Fatalf("cropped avatar dims = %dx%d", imgRow.Width.Int64, imgRow.Height.Int64)
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, imgRow.Path))
	if err != nil {
		t.Fatal(err)
	}
	if w, h, derr := imageinfo.Dimensions(raw); derr != nil || w != 400 || h != 400 {
		t.Fatalf("stored avatar = %dx%d err=%v", w, h, derr)
	}
	if _, err := jpeg.Decode(bytes.NewReader(raw)); err != nil {
		t.Fatalf("stored avatar is not a JPEG: %v", err)
	}
}
