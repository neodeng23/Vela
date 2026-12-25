package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/imageinfo"
	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/transcode"
)

const avatarMaxBytes = 16 << 20

// avatarCrop is a normalized rectangular crop (0..1) relative to the source.
// The server forces the result to a square using the smaller side, centered.
type avatarCrop struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

type avatarRequest struct {
	URL      string      `json:"url"`
	Category string      `json:"category"`
	File     string      `json:"file"`
	Source   string      `json:"source"`
	Crop     *avatarCrop `json:"crop"`
}

// handlePersonAvatar installs a manually chosen avatar from a URL (including
// Gfriends candidates) or a multipart upload, cropping to a 512x512 square
// with the requested crop and recording image + override references.
func (s *server) handlePersonAvatar(w http.ResponseWriter, r *http.Request) {
	id, err := strconvParseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid person id")
		return
	}
	if s.dataDir == "" {
		writeError(w, http.StatusInternalServerError, "data dir unavailable")
		return
	}
	ctx := r.Context()
	if _, err := s.q.GetPersonRaw(ctx, id); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "person not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var req avatarRequest
	var data []byte
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(avatarMaxBytes + (1 << 20)); err != nil {
			writeError(w, http.StatusBadRequest, "invalid multipart form")
			return
		}
		file, _, ferr := r.FormFile("file")
		if ferr != nil {
			writeError(w, http.StatusBadRequest, "file is required")
			return
		}
		data, err = io.ReadAll(io.LimitReader(file, avatarMaxBytes+1))
		file.Close()
		if err != nil {
			writeError(w, http.StatusBadRequest, "read upload failed")
			return
		}
		if len(data) == 0 || len(data) > avatarMaxBytes {
			writeError(w, http.StatusBadRequest, "image must be between 1 byte and 16 MiB")
			return
		}
		req.Source = strings.TrimSpace(r.FormValue("source"))
		if req.Source == "" {
			req.Source = "upload"
		}
		if raw := r.FormValue("crop"); raw != "" {
			var c avatarCrop
			if err := json.Unmarshal([]byte(raw), &c); err != nil {
				writeError(w, http.StatusBadRequest, "invalid crop JSON")
				return
			}
			req.Crop = &c
		}
	} else {
		if err := jsonDecoderBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		if req.Category != "" || req.File != "" {
			entryURL, lerr := s.gfriendsEntryURL(ctx, req.Category, req.File)
			if lerr != nil {
				writeError(w, http.StatusBadRequest, lerr.Error())
				return
			}
			req.URL = entryURL
			if req.Source == "" {
				req.Source = "gfriends"
			}
		}
		if req.URL == "" {
			writeError(w, http.StatusBadRequest, "url, category+file or multipart file is required")
			return
		}
		data, err = fetchAvatarImage(ctx, req.URL)
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		if req.Source == "" {
			req.Source = "url"
		}
	}

	wpx, hpx, derr := imageinfo.Dimensions(data)
	if derr != nil || wpx <= 0 || hpx <= 0 {
		writeError(w, http.StatusBadRequest, "unsupported or corrupt image")
		return
	}
	out, oerr := renderSquareAvatar(ctx, s.dataDir, data, wpx, hpx, req.Crop)
	if oerr != nil {
		writeError(w, http.StatusBadRequest, oerr.Error())
		return
	}

	relDir := filepath.Join("images", "people", fmt.Sprintf("%d", id))
	if err := os.MkdirAll(filepath.Join(s.dataDir, relDir), 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	relPath := filepath.ToSlash(filepath.Join(relDir, fmt.Sprintf("avatar-%d.jpg", time.Now().UnixNano())))
	full := filepath.Join(s.dataDir, filepath.FromSlash(relPath))
	if err := os.WriteFile(full, out, 0o644); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	res, err := s.q.InsertPersonAvatar(ctx, model.InsertPersonAvatarParams{
		PersonID:  sql.NullInt64{Int64: id, Valid: true},
		Path:      relPath,
		Width:     sql.NullInt64{Int64: 512, Valid: true},
		Height:    sql.NullInt64{Int64: 512, Valid: true},
		SourceUrl: nsStr(req.URL),
		Source:    nsStr("avatar:" + req.Source),
		CreatedAt: model.Now(),
	})
	if err != nil {
		_ = os.Remove(full)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	imgID, _ := res.LastInsertId()
	if err := s.q.SetPersonImageOverride(ctx, model.SetPersonImageOverrideParams{
		ImageID:         sql.NullInt64{Int64: imgID, Valid: true},
		ImageOverrideID: sql.NullInt64{Int64: imgID, Valid: true},
		UpdatedAt:       model.Now(),
		ID:              id,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "image_id": imgID, "path": relPath, "width": 512, "height": 512, "source": req.Source,
	})
}

func (s *server) gfriendsEntryURL(ctx context.Context, category, file string) (string, error) {
	idx, err := s.loadGfriendsIndex(ctx)
	if err != nil {
		return "", fmt.Errorf("gfriends index unavailable: %w", err)
	}
	for _, list := range idx.byName {
		for _, e := range list {
			if e.Category == category && e.File == file {
				return e.URL, nil
			}
		}
	}
	return "", errors.New("gfriends entry not found in index")
}

func fetchAvatarImage(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("url must be http(s)")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "vela/0.1")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("avatar download HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, avatarMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > avatarMaxBytes {
		return nil, errors.New("avatar image too large or empty")
	}
	return data, nil
}

// renderSquareAvatar converts any supported image into a 512x512 JPEG using
// ffmpeg (EXIF autorotate is on by default).
func renderSquareAvatar(ctx context.Context, dataDir string, data []byte, wpx, hpx int, crop *avatarCrop) ([]byte, error) {
	x, y, w, h := 0.0, 0.0, 1.0, 1.0
	if crop != nil {
		x, y, w, h = crop.X, crop.Y, crop.W, crop.H
	}
	if w <= 0 || h <= 0 {
		return nil, errors.New("crop width/height must be positive")
	}
	clamp01 := func(v float64) float64 {
		if v < 0 {
			return 0
		}
		if v > 1 {
			return 1
		}
		return v
	}
	x, y, w, h = clamp01(x), clamp01(y), clamp01(w), clamp01(h)
	if x+w > 1 {
		w = 1 - x
	}
	if y+h > 1 {
		h = 1 - y
	}
	cw := int(float64(wpx) * w)
	ch := int(float64(hpx) * h)
	side := cw
	if ch < side {
		side = ch
	}
	if side < 16 {
		return nil, errors.New("crop area is too small")
	}
	cx := int(float64(wpx)*x) + (cw-side)/2
	cy := int(float64(hpx)*y) + (ch-side)/2
	if cx < 0 {
		cx = 0
	}
	if cy < 0 {
		cy = 0
	}
	if cx+side > wpx {
		cx = wpx - side
	}
	if cy+side > hpx {
		cy = hpx - side
	}

	tmpDir := filepath.Join(dataDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return nil, err
	}
	ts := time.Now().UnixNano()
	ext := ".jpg"
	if len(data) >= 8 && data[0] == 0x89 && data[1] == 'P' && data[2] == 'N' && data[3] == 'G' {
		ext = ".png"
	} else if len(data) >= 6 && string(data[:3]) == "GIF" {
		ext = ".gif"
	} else if len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		ext = ".webp"
	}
	inPath := filepath.Join(tmpDir, fmt.Sprintf("avatar-in-%d%s", ts, ext))
	outPath := filepath.Join(tmpDir, fmt.Sprintf("avatar-out-%d.jpg", ts))
	defer os.Remove(inPath)
	defer os.Remove(outPath)
	if err := os.WriteFile(inPath, data, 0o600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	filter := fmt.Sprintf("crop=%d:%d:%d:%d,scale=512:512:flags=lanczos", side, side, cx, cy)
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-i", inPath,
		"-vf", filter, "-frames:v", "1", "-q:v", "2", outPath}
	cmd := exec.CommandContext(ctx, transcode.NewManager("").FFmpegPath, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("avatar crop: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	out, err := os.ReadFile(outPath)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("empty avatar output")
	}
	return out, nil
}
