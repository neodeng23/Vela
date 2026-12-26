package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/region"
)

type workCardJSON struct {
	ID            int64   `json:"id"`
	Kind          string  `json:"kind"`
	Title         string  `json:"title"`
	Year          int64   `json:"year,omitempty"`
	JavNumber     string  `json:"jav_number,omitempty"`
	Rating        float64 `json:"rating,omitempty"`
	RatingSource  string  `json:"rating_source,omitempty"`
	ReleaseFamily string  `json:"release_family,omitempty"`
	Region        string  `json:"region,omitempty"`
	RegionLabel   string  `json:"region_label,omitempty"`
	DurationSec   int64   `json:"duration_sec,omitempty"`
	CoverShape    string  `json:"cover_shape,omitempty"`
	PosterAspect  float64 `json:"poster_aspect,omitempty"`
	PosterID      int64   `json:"poster_id,omitempty"`
	Poster        string  `json:"poster,omitempty"`
	PositionSec   int64   `json:"position_sec,omitempty"`
	ProgressDur   int64   `json:"progress_duration,omitempty"`
	Finished      bool    `json:"finished,omitempty"`
	EpisodeCount  int64   `json:"episode_count,omitempty"`
	SeasonCount   int64   `json:"season_count,omitempty"`
}

func posterURL(id int64) string {
	if id <= 0 {
		return ""
	}
	return "/image/" + strconv.FormatInt(id, 10)
}

// handleListWorks lists works for the browse UI: optional library, kind,
// text search (title / JAV number), sort (recent|title|year|rating) and
// paging. Cards carry poster id and the saved play progress.
// parseLibraryCSV accepts a comma-separated list of positive library ids
// (single id stays compatible: "library=3"; multi: "library=3,5").
func parseLibraryCSV(raw string) []int64 {
	if strings.TrimSpace(raw) == "0" {
		// Frontend sentinel for "all libraries hidden": match no real library.
		return []int64{0}
	}
	var ids []int64
	seen := map[int64]bool{}
	for _, part := range strings.Split(raw, ",") {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil || id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}

// parseIntCSV parses a comma separated list of positive ids (duplicates and
// invalid parts ignored).
func parseIntCSV(raw string) []int64 {
	var ids []int64
	seen := map[int64]bool{}
	for _, part := range strings.Split(raw, ",") {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil || id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}

func libraryCSV(ids []int64) string {
	if len(ids) == 0 {
		return ""
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ",")
}

func (s *server) handleListWorks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	libIDs := parseLibraryCSV(q.Get("library"))
	kind := strings.TrimSpace(q.Get("kind"))
	search := strings.TrimSpace(q.Get("q"))
	personID, _ := strconv.ParseInt(q.Get("person_id"), 10, 64)
	tagIDs := parseIntCSV(q.Get("tag_ids"))
	category := strings.TrimSpace(q.Get("category"))
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 60
	}
	if limit > 200 {
		limit = 200
	}
	where := []string{"1=1"}
	var args []any
	if len(libIDs) > 0 {
		marks := strings.TrimSuffix(strings.Repeat("?,", len(libIDs)), ",")
		where = append(where, "(EXISTS (SELECT 1 FROM media_file mf WHERE mf.work_id = w.id AND mf.valid = 1 AND mf.library_id IN ("+marks+")) OR (w.kind = 'series' AND EXISTS (SELECT 1 FROM work ew JOIN media_file mf ON mf.work_id = ew.id AND mf.valid = 1 AND mf.library_id IN ("+marks+") WHERE ew.series_id = w.id)))")
		for _, id := range libIDs {
			args = append(args, id)
		}
		for _, id := range libIDs {
			args = append(args, id)
		}
	}
	if kind != "" {
		where = append(where, "w.kind = ?")
		args = append(args, kind)
	} else {
		// Episodes are shown inside their series page, never as standalone cards.
		where = append(where, "w.kind != 'episode'")
	}
	if search != "" {
		where = append(where, "(w.title LIKE ? OR COALESCE(w.jav_number, '') LIKE ?)")
		args = append(args, "%"+search+"%", "%"+search+"%")
	}
	if personID > 0 {
		where = append(where, "EXISTS (SELECT 1 FROM work_person wp WHERE wp.work_id = w.id AND wp.person_id = ?)")
		args = append(args, personID)
	}
	if category != "" {
		// mixed 影视 library: restrict to works whose files live under the
		// top-level category folder (same rule as /libraries/{id}/categories).
		like := strings.ReplaceAll(strings.ReplaceAll(category, "%", ""), "_", "") + "/%"
		where = append(where, "((EXISTS (SELECT 1 FROM media_file mf WHERE mf.work_id = w.id AND mf.valid = 1 AND mf.relative_path LIKE ?)) OR (w.kind = 'series' AND EXISTS (SELECT 1 FROM work ew JOIN media_file mf ON mf.work_id = ew.id AND mf.valid = 1 WHERE ew.series_id = w.id AND mf.relative_path LIKE ?)))")
		args = append(args, like, like)
	}
	if len(tagIDs) > 0 {
		// 多选标签：命中任一标签即匹配（OR，对齐 SakuraMedia media_tag_ids 默认语义）。
		marks := strings.TrimSuffix(strings.Repeat("?,", len(tagIDs)), ",")
		where = append(where, "EXISTS (SELECT 1 FROM work_tag wt WHERE wt.work_id = w.id AND wt.tag_id IN ("+marks+"))")
		for _, id := range tagIDs {
			args = append(args, id)
		}
	}
	// Filter dimensions (10-dev-plan B2): region / release_family / year and
	// rating ranges / maker / series_name / favorite / watched.
	if v := strings.TrimSpace(q.Get("region")); v != "" {
		where = append(where, "w.region = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(q.Get("release_family")); v != "" {
		where = append(where, "COALESCE(w.release_family, '') = ?")
		args = append(args, v)
	}
	if v, err := strconv.Atoi(q.Get("year_min")); err == nil && v > 0 {
		where = append(where, "COALESCE(w.year, 0) >= ?")
		args = append(args, v)
	}
	if v, err := strconv.Atoi(q.Get("year_max")); err == nil && v > 0 {
		where = append(where, "COALESCE(w.year, 0) <= ?")
		args = append(args, v)
	}
	if v, err := strconv.ParseFloat(q.Get("rating_min"), 64); err == nil && v > 0 {
		where = append(where, "COALESCE(w.critic_rating, 0) >= ?")
		args = append(args, v)
	}
	if v, err := strconv.ParseFloat(q.Get("rating_max"), 64); err == nil && v > 0 {
		where = append(where, "COALESCE(w.critic_rating, 0) <= ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(q.Get("maker")); v != "" {
		where = append(where, "w.maker = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(q.Get("series_name")); v != "" {
		where = append(where, "w.series_name = ?")
		args = append(args, v)
	}
	if q.Get("favorite") == "1" {
		where = append(where, "COALESCE(w.is_favorite, 0) = 1")
	}
	if v := q.Get("watched"); v == "1" || v == "0" {
		where = append(where, "COALESCE(w.is_watched, 0) = ?")
		args = append(args, v)
	}
	if v, err := strconv.Atoi(q.Get("user_rating_min")); err == nil && v > 0 {
		where = append(where, "COALESCE(w.user_rating, 0) >= ?")
		args = append(args, v)
	}
	// sort: recent (default, updated_at) | added (入库时间) | release (发行时间)
	// | title | year | rating | duration (时长) | watched (观看时长) | climax
	// (高潮次数) | random (with an optional seed so paging stays stable and a
	// refresh button can reshuffle by picking a new seed).
	seed, _ := strconv.ParseInt(strings.TrimSpace(q.Get("seed")), 10, 64)
	if seed < 0 {
		seed = -seed
	}
	seed %= 100000
	// order=asc|desc flips the sort direction for every non-random key.
	dir := "DESC"
	asc := strings.EqualFold(strings.TrimSpace(q.Get("order")), "asc")
	if asc {
		dir = "ASC"
	}
	order := "w.updated_at " + dir + ", w.id " + dir
	switch q.Get("sort") {
	case "title":
		order = "w.title COLLATE NOCASE " + dir + ", w.id " + dir
	case "year":
		order = "COALESCE(w.year, 0) " + dir + ", w.id " + dir
	case "rating":
		order = "COALESCE(w.critic_rating, 0) " + dir + ", w.id " + dir
	case "added":
		// 入库时间 = 该作品最新一个有效文件的入库时间：重复/新版文件进来后跟着
		// 新版的时间走；新版文件被删掉（只剩旧版）时自动回落到剩下文件里最新的
		// 那个。剧集取各集文件的最大值。没有有效文件时回退 work.created_at。
		order = "COALESCE((SELECT MAX(mf.created_at) FROM media_file mf WHERE mf.valid = 1 AND (mf.work_id = w.id OR mf.work_id IN (SELECT ew.id FROM work ew WHERE ew.series_id = w.id))), w.created_at) " + dir + ", w.id " + dir
	case "release":
		if asc {
			order = "CASE WHEN COALESCE(w.release_date, '') = '' THEN 1 ELSE 0 END ASC, w.release_date ASC, COALESCE(w.year, 0) ASC, w.id ASC"
		} else {
			order = "CASE WHEN COALESCE(w.release_date, '') = '' THEN 1 ELSE 0 END ASC, w.release_date DESC, COALESCE(w.year, 0) DESC, w.id DESC"
		}
	case "duration":
		order = "COALESCE(w.duration_sec, 0) " + dir + ", w.id " + dir
	case "watched":
		order = "COALESCE(p.position_sec, 0) " + dir + ", w.id " + dir
	case "climax":
		if asc {
			order = "CASE WHEN COALESCE(w.climax_count, 0) = 0 THEN 1 ELSE 0 END ASC, COALESCE(w.climax_count, 0) ASC, w.id ASC"
		} else {
			order = "CASE WHEN COALESCE(w.climax_count, 0) = 0 THEN 1 ELSE 0 END ASC, COALESCE(w.climax_count, 0) DESC, w.id DESC"
		}
	case "random":
		if seed > 0 {
			// Deterministic seeded shuffle (sin-hash): the same seed keeps the
			// order stable across pages while a refresh button reshuffles by
			// picking a new seed.
			h := fmt.Sprintf("(sin(w.id * 12.9898 + %d * 78.233) * 43758.5453)", seed)
			order = fmt.Sprintf("(%s - floor(%s)), w.id", h, h)
		} else {
			order = "RANDOM()"
		}
	}
	whereSQL := strings.Join(where, " AND ")
	var total int64
	if err := s.db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM work w WHERE "+whereSQL, args...).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	listArgs := append(append([]any{}, args...), limit, (page-1)*limit)
	rows, err := s.db.QueryContext(r.Context(), `
SELECT w.id, w.kind, w.title, w.year, w.jav_number, w.critic_rating, w.field_owners, w.release_family, w.region, w.duration_sec,
       COALESCE((SELECT i.id FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1),
                (SELECT i.id FROM image i JOIN work ew ON ew.id = i.work_id WHERE ew.series_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0) AS poster_id,
       COALESCE((SELECT i.width FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1),
                (SELECT i.width FROM image i JOIN work ew ON ew.id = i.work_id WHERE ew.series_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0) AS poster_width,
       COALESCE((SELECT i.height FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1),
                (SELECT i.height FROM image i JOIN work ew ON ew.id = i.work_id WHERE ew.series_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0) AS poster_height,
       COALESCE(p.position_sec, 0), COALESCE(p.duration_sec, 0), COALESCE(p.finished, 0),
       COALESCE((SELECT COUNT(*) FROM work ew JOIN media_file mf ON mf.work_id = ew.id AND mf.valid = 1 WHERE ew.series_id = w.id AND ew.kind = 'episode'), 0),
       COALESCE((SELECT COUNT(DISTINCT ew.season_id) FROM work ew JOIN media_file mf ON mf.work_id = ew.id AND mf.valid = 1 WHERE ew.series_id = w.id AND ew.kind = 'episode'), 0)
FROM work w LEFT JOIN play_progress p ON p.work_id = w.id
WHERE `+whereSQL+` ORDER BY `+order+` LIMIT ? OFFSET ?`, listArgs...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	items := []workCardJSON{}
	for rows.Next() {
		var it workCardJSON
		var year, dur, pos, pdur, finished sql.NullInt64
		var rating sql.NullFloat64
		var jav, fam, reg, owners sql.NullString
		var posterID, posterW, posterH, epCount, seasonCount int64
		if err := rows.Scan(&it.ID, &it.Kind, &it.Title, &year, &jav, &rating, &owners, &fam, &reg, &dur, &posterID, &posterW, &posterH, &pos, &pdur, &finished, &epCount, &seasonCount); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		it.Year = year.Int64
		it.JavNumber = jav.String
		it.Rating = rating.Float64
		it.RatingSource = ratingSourceFromOwners(owners.String)
		it.ReleaseFamily = fam.String
		it.Region = reg.String
		it.RegionLabel = region.Label(reg.String)
		it.DurationSec = dur.Int64
		it.CoverShape = coverShapeForImage(posterW, posterH, it.Kind)
		if posterW > 0 && posterH > 0 {
			it.PosterAspect = math.Round(float64(posterW)/float64(posterH)*1000) / 1000
		}
		it.PosterID = posterID
		it.Poster = posterURL(posterID)
		it.PositionSec = pos.Int64
		it.ProgressDur = pdur.Int64
		it.Finished = finished.Int64 != 0
		it.EpisodeCount = epCount
		it.SeasonCount = seasonCount
		items = append(items, it)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "limit": limit})
}

// handleImage serves a stored image (poster/backdrop/still). ?w<=480 uses the
// thumbnail path when one exists; otherwise the original path is served.
func (s *server) handleImage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid image id")
		return
	}
	im, err := s.q.GetImage(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	root := s.dataDir
	origFull := filepath.Join(root, filepath.FromSlash(im.Path))
	if root == "" || !strings.HasPrefix(filepath.Clean(origFull), filepath.Clean(root)+string(os.PathSeparator)) {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	rel := im.Path
	wv, _ := strconv.Atoi(r.URL.Query().Get("w"))
	switch {
	case wv > 0 && wv <= 480:
		if im.ThumbPath.Valid && im.ThumbPath.String != "" {
			rel = im.ThumbPath.String
		} else if got, ok := s.ensureImageDerivative(r.Context(), im, id, "thumbs", wv); ok {
			rel = got
		}
	case wv > 480 && wv <= 1280:
		if im.MidPath.Valid && im.MidPath.String != "" {
			rel = im.MidPath.String
		} else if got, ok := s.ensureImageDerivative(r.Context(), im, id, "mid", 800); ok {
			rel = got
		}
	}
	full := filepath.Join(root, filepath.FromSlash(rel))
	if root == "" || !strings.HasPrefix(filepath.Clean(full), filepath.Clean(root)+string(os.PathSeparator)) {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	f, err := os.Open(full)
	if err != nil {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	if ct := mime.TypeByExtension(filepath.Ext(full)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeContent(w, r, filepath.Base(full), st.ModTime(), f)
}

// ensureImageDerivative lazily generates a smaller copy of an image (dir
// "thumbs" for ?w<=480, "mid" for ?w<=1280) and records its path. Generation
// is serialized per image+size so one target never runs two ffmpeg processes,
// and holds imageMu.RLock so image cleanup (imageMu.Lock) waits for it while
// different images generate in parallel.
func (s *server) ensureImageDerivative(ctx context.Context, im model.Image, id int64, dir string, width int) (string, bool) {
	rel := "images/" + dir + "/" + strconv.FormatInt(id, 10) + ".jpg"
	release, err := s.imageGen.acquire(ctx, dir+":"+strconv.FormatInt(id, 10))
	if err != nil {
		return "", false
	}
	defer release()
	s.imageMu.RLock()
	defer s.imageMu.RUnlock()
	full := filepath.Join(s.dataDir, filepath.FromSlash(rel))
	if _, err := os.Stat(full); err == nil {
		return rel, true
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", false
	}
	origFull := filepath.Join(s.dataDir, filepath.FromSlash(im.Path))
	if err := s.generateImageThumb(ctx, origFull, full, width); err != nil {
		return "", false
	}
	switch dir {
	case "thumbs":
		_ = s.q.SetImageThumbPath(ctx, model.SetImageThumbPathParams{
			ThumbPath: sql.NullString{String: rel, Valid: true}, ID: id,
		})
	case "mid":
		_ = s.q.SetImageMidPath(ctx, model.SetImageMidPathParams{
			MidPath: sql.NullString{String: rel, Valid: true}, ID: id,
		})
	}
	return rel, true
}

// generateImageThumb lazily scales a poster down to width px via ffmpeg.
func (s *server) generateImageThumb(ctx context.Context, src, dst string, width int) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-i", src,
		"-vf", fmt.Sprintf("scale=%d:-2", width), "-frames:v", "1", "-q:v", "4", dst}
	cmd := exec.CommandContext(ctx, s.ffmpegPath(), args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("generate thumb: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

type progressRequest struct {
	MediaFileID int64 `json:"media_file_id"`
	PositionSec int64 `json:"position_sec"`
	DurationSec int64 `json:"duration_sec"`
	Finished    bool  `json:"finished"`
}

// handlePutProgress saves the play position for one work.
func (s *server) handlePutProgress(w http.ResponseWriter, r *http.Request) {
	workID, err := strconv.ParseInt(r.PathValue("workId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid work id")
		return
	}
	var req progressRequest
	if err := jsonDecoderBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.PositionSec < 0 || req.DurationSec < 0 {
		writeError(w, http.StatusBadRequest, "position_sec and duration_sec must be >= 0")
		return
	}
	if _, err := s.q.GetWork(r.Context(), workID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "work not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	fileID := sql.NullInt64{}
	if req.MediaFileID > 0 {
		fileID = sql.NullInt64{Int64: req.MediaFileID, Valid: true}
	}
	if err := s.q.UpsertPlayProgress(r.Context(), model.UpsertPlayProgressParams{
		WorkID: workID, MediaFileID: fileID,
		PositionSec: req.PositionSec, DurationSec: sql.NullInt64{Int64: req.DurationSec, Valid: req.DurationSec > 0},
		Finished: boolInt(req.Finished), UpdatedAt: model.Now(),
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// handleContinueWatching lists unfinished plays (position > 5s) for the home row.
func (s *server) handleContinueWatching(w http.ResponseWriter, r *http.Request) {
	libs := parseLibraryCSV(r.URL.Query().Get("library"))
	rows, err := s.q.ListContinueWatching(r.Context(), model.ListContinueWatchingParams{
		LibraryCsv: libraryCSV(libs),
		Limit:      20,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		title := row.Title
		posterID := row.PosterID
		if row.Kind == "episode" {
			var seriesID sql.NullInt64
			if err := s.db.QueryRowContext(r.Context(), `SELECT series_id FROM work WHERE id = ?`, row.WorkID).Scan(&seriesID); err == nil && seriesID.Valid {
				var seriesTitle string
				if err := s.db.QueryRowContext(r.Context(), `SELECT title FROM work WHERE id = ?`, seriesID.Int64).Scan(&seriesTitle); err == nil && seriesTitle != "" {
					title = seriesTitle + " · " + row.Title
				}
				if posterID == 0 {
					_ = s.db.QueryRowContext(r.Context(), `SELECT id FROM image WHERE work_id = ? AND kind = 'poster' ORDER BY id LIMIT 1`, seriesID.Int64).Scan(&posterID)
				}
			}
		}
		item := map[string]any{
			"work_id": row.WorkID, "title": title, "kind": row.Kind,
			"cover_shape":  coverShapeForKind(row.Kind),
			"position_sec": row.PositionSec, "duration_sec": row.DurationSec.Int64,
			"updated_at": row.UpdatedAt, "poster": posterURL(posterID),
		}
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
