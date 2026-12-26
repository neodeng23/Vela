package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/neodeng23/Vela/core/naming"
	"github.com/neodeng23/Vela/core/region"
)

// Library browsing hierarchy:
//   - /api/libraries/{id}/categories       top-level folder categories (mixed 影视 library)
//   - /api/libraries/{id}/category?path=   series cards or movie cards inside one category
//   - /api/series/{id}                     series metadata + seasons/episodes
//   - /api/libraries/{id}/folders?path=    actual folder tree built from scanned relative paths

var categoryLabels = map[string]string{
	"国内电影":  "国产电影",
	"国剧":    "国产电视剧",
	"国产剧":   "国产电视剧",
	"欧美剧集":  "欧美电视剧",
	"欧美电视剧": "欧美电视剧",
	"欧美电影":  "欧美电影",
	"亚洲电影":  "亚洲电影",
	"纪录片":   "纪录片",
	"动漫":    "动漫",
}

var categoryRanks = map[string]int{
	"国内电影": 1, "国产电影": 1,
	"国剧": 2, "国产剧": 2, "国产电视剧": 2,
	"欧美电影": 3,
	"欧美剧集": 4, "欧美电视剧": 4,
	"亚洲电影": 5,
	"纪录片":  6,
	"动漫":   7,
}

func categoryLabel(folder string) string {
	if l, ok := categoryLabels[folder]; ok {
		return l
	}
	return folder
}

func categoryRank(folder string) int {
	if r, ok := categoryRanks[folder]; ok {
		return r
	}
	return 100
}

func topFolder(rel string) string {
	rel = strings.TrimPrefix(strings.ReplaceAll(rel, "\\", "/"), "/")
	if i := strings.IndexByte(rel, '/'); i > 0 {
		return rel[:i]
	}
	return ""
}

func normalizeFolderPath(raw string) (string, bool) {
	raw = strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	raw = strings.Trim(raw, "/")
	if raw == "" {
		return "", true
	}
	parts := strings.Split(raw, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return "", false
		}
	}
	return strings.Join(parts, "/"), true
}

type categoryJSON struct {
	Path         string `json:"path"`
	Label        string `json:"label"`
	Kind         string `json:"kind"` // series | movie | mixed
	WorkCount    int64  `json:"work_count"`
	VideoCount   int64  `json:"video_count"`
	EpisodeCount int64  `json:"episode_count,omitempty"`
	SeriesCount  int64  `json:"series_count,omitempty"`
	MovieCount   int64  `json:"movie_count,omitempty"`
	PosterID     int64  `json:"poster_id,omitempty"`
	Poster       string `json:"poster,omitempty"`
}

type categoryStats struct {
	folder      string
	kind        string
	videoCount  int64
	episodeCnt  int64
	seriesCount int64
	movieCount  int64
}

func (s *server) categoryStatsFor(ctx context.Context, libID int64, folder string) (categoryStats, error) {
	prefix := folder + "/"
	var st categoryStats
	st.folder = folder
	err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*),
       COUNT(DISTINCT CASE WHEN w.kind='episode' THEN w.id END),
       COUNT(DISTINCT CASE WHEN w.kind='episode' AND w.series_id IS NOT NULL THEN w.series_id END),
       COUNT(DISTINCT CASE WHEN w.kind='movie' THEN w.id END)
FROM media_file mf JOIN work w ON w.id = mf.work_id
WHERE mf.library_id = ? AND mf.valid = 1 AND substr(mf.relative_path, 1, length(?)) = ?`,
		libID, prefix, prefix).Scan(&st.videoCount, &st.episodeCnt, &st.seriesCount, &st.movieCount)
	if err != nil {
		return st, err
	}
	switch {
	case st.seriesCount > 0 && st.movieCount == 0:
		st.kind = "series"
	case st.movieCount > 0 && st.seriesCount == 0:
		st.kind = "movie"
	case st.seriesCount > 0 && st.movieCount > 0:
		st.kind = "mixed"
	default:
		st.kind = "movie"
	}
	return st, nil
}

func (s *server) categoryPosterID(ctx context.Context, libID int64, folder, kind string) int64 {
	prefix := folder + "/"
	var id int64
	var query string
	if kind == "series" {
		query = `SELECT i.id FROM image i WHERE i.kind='poster' AND i.work_id IN (
SELECT w.series_id FROM work w JOIN media_file mf ON mf.work_id=w.id AND mf.valid=1 AND mf.library_id=?
WHERE w.kind='episode' AND w.series_id IS NOT NULL AND substr(mf.relative_path,1,length(?))=?)
ORDER BY i.id LIMIT 1`
	} else {
		query = `SELECT i.id FROM image i WHERE i.kind='poster' AND i.work_id IN (
SELECT w.id FROM work w JOIN media_file mf ON mf.work_id=w.id AND mf.valid=1 AND mf.library_id=?
WHERE w.kind='movie' AND substr(mf.relative_path,1,length(?))=?)
ORDER BY i.id LIMIT 1`
	}
	_ = s.db.QueryRowContext(ctx, query, libID, prefix, prefix).Scan(&id)
	return id
}

func (s *server) handleLibraryCategories(w http.ResponseWriter, r *http.Request) {
	libID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || libID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid library id")
		return
	}
	if _, err := s.q.GetLibrary(r.Context(), libID); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `
SELECT substr(mf.relative_path, 1, instr(mf.relative_path, '/') - 1) AS folder,
       COUNT(*),
       COUNT(DISTINCT CASE WHEN w.kind='episode' THEN w.id END),
       COUNT(DISTINCT CASE WHEN w.kind='episode' AND w.series_id IS NOT NULL THEN w.series_id END),
       COUNT(DISTINCT CASE WHEN w.kind='movie' THEN w.id END)
FROM media_file mf JOIN work w ON w.id = mf.work_id
WHERE mf.library_id = ? AND mf.valid = 1 AND instr(mf.relative_path, '/') > 0
GROUP BY folder`, libID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	items := []categoryJSON{}
	for rows.Next() {
		var st categoryStats
		if err := rows.Scan(&st.folder, &st.videoCount, &st.episodeCnt, &st.seriesCount, &st.movieCount); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if strings.TrimSpace(st.folder) == "" {
			continue
		}
		switch {
		case st.seriesCount > 0 && st.movieCount == 0:
			st.kind = "series"
		case st.movieCount > 0 && st.seriesCount == 0:
			st.kind = "movie"
		case st.seriesCount > 0 && st.movieCount > 0:
			st.kind = "mixed"
		default:
			st.kind = "movie"
		}
		c := categoryJSON{
			Path: st.folder, Label: categoryLabel(st.folder), Kind: st.kind,
			VideoCount: st.videoCount, EpisodeCount: st.episodeCnt, SeriesCount: st.seriesCount, MovieCount: st.movieCount,
		}
		if st.kind == "series" {
			c.WorkCount = st.seriesCount
		} else if st.kind == "movie" {
			c.WorkCount = st.movieCount
		} else {
			c.WorkCount = st.seriesCount + st.movieCount
		}
		items = append(items, c)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = rows.Close()
	for i := range items {
		items[i].PosterID = s.categoryPosterID(r.Context(), libID, items[i].Path, items[i].Kind)
		items[i].Poster = posterURL(items[i].PosterID)
	}
	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := categoryRank(items[i].Path), categoryRank(items[j].Path)
		if ri != rj {
			return ri < rj
		}
		return items[i].Path < items[j].Path
	})
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

type seriesCardJSON struct {
	ID           int64   `json:"id"`
	Type         string  `json:"type"` // "series"
	Kind         string  `json:"kind"`
	Title        string  `json:"title"`
	Year         int64   `json:"year,omitempty"`
	Rating       float64 `json:"rating,omitempty"`
	RatingSource string  `json:"rating_source,omitempty"`
	PosterID     int64   `json:"poster_id,omitempty"`
	Poster       string  `json:"poster,omitempty"`
	CoverShape   string  `json:"cover_shape,omitempty"`
	EpisodeCount int64   `json:"episode_count"`
	SeasonCount  int64   `json:"season_count"`
}

func (s *server) queryMovieCards(ctx context.Context, libID int64, prefix string) ([]workCardJSON, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT w.id, w.kind, w.title, w.year, w.jav_number, w.critic_rating, w.field_owners, w.release_family, w.region, w.duration_sec,
       COALESCE((SELECT i.id FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0),
       COALESCE((SELECT i.width FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0),
       COALESCE((SELECT i.height FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0),
       COALESCE(p.position_sec, 0), COALESCE(p.duration_sec, 0), COALESCE(p.finished, 0)
FROM work w LEFT JOIN play_progress p ON p.work_id = w.id
WHERE w.kind = 'movie' AND EXISTS (
  SELECT 1 FROM media_file mf WHERE mf.work_id = w.id AND mf.valid = 1 AND mf.library_id = ?
    AND substr(mf.relative_path, 1, length(?)) = ?
)
ORDER BY w.updated_at DESC, w.id DESC`, libID, prefix, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []workCardJSON{}
	for rows.Next() {
		var it workCardJSON
		var year, dur, pos, pdur, finished, posterID, posterW, posterH sql.NullInt64
		var rating sql.NullFloat64
		var jav, fam, reg, owners sql.NullString
		if err := rows.Scan(&it.ID, &it.Kind, &it.Title, &year, &jav, &rating, &owners, &fam, &reg, &dur,
			&posterID, &posterW, &posterH, &pos, &pdur, &finished); err != nil {
			return nil, err
		}
		it.Year = year.Int64
		it.JavNumber = jav.String
		it.Rating = rating.Float64
		it.RatingSource = ratingSourceFromOwners(owners.String)
		it.ReleaseFamily = fam.String
		it.Region = reg.String
		it.RegionLabel = region.Label(reg.String)
		it.DurationSec = dur.Int64
		it.CoverShape = coverShapeForImage(posterW.Int64, posterH.Int64, it.Kind)
		if posterW.Int64 > 0 && posterH.Int64 > 0 {
			it.PosterAspect = math.Round(float64(posterW.Int64)/float64(posterH.Int64)*1000) / 1000
		}
		it.PosterID = posterID.Int64
		it.Poster = posterURL(it.PosterID)
		it.PositionSec = pos.Int64
		it.ProgressDur = pdur.Int64
		it.Finished = finished.Int64 != 0
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *server) querySeriesCards(ctx context.Context, libID int64, prefix string) ([]seriesCardJSON, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT sw.id, sw.title, COALESCE(sw.year, 0), COALESCE(sw.critic_rating, 0), sw.field_owners,
       COALESCE((SELECT i.id FROM image i WHERE i.work_id = sw.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0),
       COUNT(DISTINCT ew.id), COUNT(DISTINCT ew.season_id)
FROM work ew
JOIN media_file mf ON mf.work_id = ew.id AND mf.valid = 1 AND mf.library_id = ?
JOIN work sw ON sw.id = ew.series_id
WHERE ew.kind = 'episode' AND substr(mf.relative_path, 1, length(?)) = ?
GROUP BY sw.id
ORDER BY COALESCE(NULLIF(sw.sort_title, ''), sw.title) COLLATE NOCASE ASC, sw.id ASC`, libID, prefix, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []seriesCardJSON{}
	for rows.Next() {
		var it seriesCardJSON
		var owners sql.NullString
		if err := rows.Scan(&it.ID, &it.Title, &it.Year, &it.Rating, &owners, &it.PosterID, &it.EpisodeCount, &it.SeasonCount); err != nil {
			return nil, err
		}
		it.Type = "series"
		it.Kind = "series"
		it.RatingSource = ratingSourceFromOwners(owners.String)
		it.CoverShape = "portrait"
		it.Poster = posterURL(it.PosterID)
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *server) handleLibraryCategoryItems(w http.ResponseWriter, r *http.Request) {
	libID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || libID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid library id")
		return
	}
	path, ok := normalizeFolderPath(r.URL.Query().Get("path"))
	if !ok || path == "" {
		writeError(w, http.StatusBadRequest, "invalid category path")
		return
	}
	if _, err := s.q.GetLibrary(r.Context(), libID); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Category paths are top-level folders; reject nested paths.
	if strings.Contains(path, "/") {
		writeError(w, http.StatusBadRequest, "category path must be a top-level folder")
		return
	}
	st, err := s.categoryStatsFor(r.Context(), libID, path)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if st.videoCount == 0 {
		writeError(w, http.StatusNotFound, "category not found")
		return
	}
	prefix := path + "/"
	items := []any{}
	if st.seriesCount > 0 {
		cards, err := s.querySeriesCards(r.Context(), libID, prefix)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, c := range cards {
			items = append(items, c)
		}
	}
	if st.movieCount > 0 {
		cards, err := s.queryMovieCards(r.Context(), libID, prefix)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, c := range cards {
			items = append(items, c)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"category": map[string]any{
			"path": path, "label": categoryLabel(path), "kind": st.kind,
			"work_count": st.seriesCount + st.movieCount, "video_count": st.videoCount,
			"episode_count": st.episodeCnt, "series_count": st.seriesCount, "movie_count": st.movieCount,
		},
		"items": items,
		"total": len(items),
	})
}

type seriesEpisodeJSON struct {
	ID            int64  `json:"id"`
	Title         string `json:"title"`
	EpisodeNumber int64  `json:"episode_number"`
	DurationSec   int64  `json:"duration_sec,omitempty"`
	PositionSec   int64  `json:"position_sec,omitempty"`
	ProgressDur   int64  `json:"progress_duration,omitempty"`
	Finished      bool   `json:"finished,omitempty"`
	FileID        int64  `json:"file_id,omitempty"`
	RelativePath  string `json:"relative_path,omitempty"`
}

type seriesSeasonJSON struct {
	ID           int64               `json:"id"`
	SeasonNumber int64               `json:"season_number"`
	Name         string              `json:"name,omitempty"`
	Episodes     []seriesEpisodeJSON `json:"episodes"`
}

type seriesDetailJSON struct {
	ID                  int64              `json:"id"`
	Kind                string             `json:"kind"`
	Title               string             `json:"title"`
	OriginalTitle       string             `json:"original_title,omitempty"`
	Year                int64              `json:"year,omitempty"`
	ReleaseDate         string             `json:"release_date,omitempty"`
	EndDate             string             `json:"end_date,omitempty"`
	Synopsis            string             `json:"synopsis,omitempty"`
	CriticRating        float64            `json:"critic_rating,omitempty"`
	CriticRatingSource  string             `json:"critic_rating_source,omitempty"`
	Genres              json.RawMessage    `json:"genres,omitempty"`
	ProductionCountries json.RawMessage    `json:"production_countries,omitempty"`
	TMDBID              string             `json:"tmdb_id,omitempty"`
	PosterID            int64              `json:"poster_id,omitempty"`
	Poster              string             `json:"poster,omitempty"`
	BackdropID          int64              `json:"backdrop_id,omitempty"`
	Backdrop            string             `json:"backdrop,omitempty"`
	LibraryID           int64              `json:"library_id,omitempty"`
	LibraryName         string             `json:"library_name,omitempty"`
	CategoryPath        string             `json:"category_path,omitempty"`
	CategoryLabel       string             `json:"category_label,omitempty"`
	EpisodeCount        int                `json:"episode_count"`
	Seasons             []seriesSeasonJSON `json:"seasons"`
	ScrapeRecords       []scrapeRecordJSON `json:"scrape_records"`
}

func (s *server) handleSeriesDetail(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid series id")
		return
	}
	ctx := r.Context()
	wk, err := s.q.GetWork(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && wk.Kind != "series") {
		writeError(w, http.StatusNotFound, "series not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := seriesDetailJSON{
		ID: wk.ID, Kind: wk.Kind, Title: wk.Title, OriginalTitle: wk.OriginalTitle.String,
		Year: wk.Year.Int64, ReleaseDate: wk.ReleaseDate.String, EndDate: wk.EndDate.String,
		Synopsis: wk.Synopsis.String, CriticRating: wk.CriticRating.Float64,
		CriticRatingSource: ratingSourceFromOwners(wk.FieldOwners),
		Genres:             rawOrEmpty(wk.Genres.String), ProductionCountries: rawOrEmpty(wk.ProductionCountries.String),
		TMDBID: wk.TmdbID.String, Seasons: []seriesSeasonJSON{}, ScrapeRecords: []scrapeRecordJSON{},
	}
	images, err := s.q.ListWorkImages(ctx, sql.NullInt64{Int64: id, Valid: true})
	if err == nil {
		for _, im := range images {
			switch im.Kind {
			case "poster":
				if out.PosterID == 0 {
					out.PosterID = im.ID
				}
			case "backdrop":
				if out.BackdropID == 0 {
					out.BackdropID = im.ID
				}
			}
		}
	}
	if out.PosterID == 0 && out.BackdropID > 0 {
		out.PosterID = out.BackdropID
	}
	out.Poster = posterURL(out.PosterID)
	out.Backdrop = posterURL(out.BackdropID)

	// Library / category context from the first episode file.
	var libID int64
	var libName, relPath string
	err = s.db.QueryRowContext(ctx, `
SELECT mf.library_id, l.name, mf.relative_path
FROM work ew JOIN media_file mf ON mf.work_id = ew.id AND mf.valid = 1
JOIN library l ON l.id = mf.library_id
WHERE ew.series_id = ? ORDER BY ew.id LIMIT 1`, id).Scan(&libID, &libName, &relPath)
	if err == nil {
		out.LibraryID = libID
		out.LibraryName = libName
		out.CategoryPath = topFolder(relPath)
		out.CategoryLabel = categoryLabel(out.CategoryPath)
	}

	rows, err := s.db.QueryContext(ctx, `
SELECT ew.id, ew.title, COALESCE(ew.episode_number, 0), COALESCE(ew.season_id, 0),
       COALESCE(s.season_number, 0), COALESCE(s.name, ''),
       COALESCE(ew.duration_sec, COALESCE((SELECT mf.duration_sec FROM media_file mf WHERE mf.work_id = ew.id AND mf.valid = 1 ORDER BY mf.id LIMIT 1), 0), 0),
       COALESCE(p.position_sec, 0), COALESCE(p.duration_sec, 0), COALESCE(p.finished, 0),
       COALESCE((SELECT mf.id FROM media_file mf WHERE mf.work_id = ew.id AND mf.valid = 1 AND mf.file_kind = 'video' ORDER BY mf.id LIMIT 1), 0),
       COALESCE((SELECT mf.relative_path FROM media_file mf WHERE mf.work_id = ew.id AND mf.valid = 1 AND mf.file_kind = 'video' ORDER BY mf.id LIMIT 1), '')
FROM work ew
LEFT JOIN season s ON s.id = ew.season_id
LEFT JOIN play_progress p ON p.work_id = ew.id
WHERE ew.series_id = ? AND ew.kind = 'episode'
ORDER BY COALESCE(s.season_number, 0) ASC, COALESCE(ew.episode_number, 0) ASC, ew.id ASC`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	seasonIndex := map[int64]int{}
	for rows.Next() {
		var ep seriesEpisodeJSON
		var seasonID, seasonNumber int64
		var seasonName string
		var pos, pdur, finished int64
		if err := rows.Scan(&ep.ID, &ep.Title, &ep.EpisodeNumber, &seasonID, &seasonNumber, &seasonName,
			&ep.DurationSec, &pos, &pdur, &finished, &ep.FileID, &ep.RelativePath); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		ep.PositionSec = pos
		ep.ProgressDur = pdur
		ep.Finished = finished != 0
		idx, ok := seasonIndex[seasonID]
		if !ok {
			out.Seasons = append(out.Seasons, seriesSeasonJSON{ID: seasonID, SeasonNumber: seasonNumber, Name: seasonName, Episodes: []seriesEpisodeJSON{}})
			idx = len(out.Seasons) - 1
			seasonIndex[seasonID] = idx
		}
		out.Seasons[idx].Episodes = append(out.Seasons[idx].Episodes, ep)
		out.EpisodeCount++
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	records, err := s.q.ListScrapeRecordsByWork(ctx, id)
	if err == nil {
		for _, rc := range records {
			out.ScrapeRecords = append(out.ScrapeRecords, scrapeRecordJSON{
				Source: rc.Source, Status: rc.Status, SourceID: rc.SourceID.String,
				SourceURL: rc.SourceUrl.String, Message: rc.Message.String, ScrapedAt: rc.ScrapedAt,
			})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type folderDirJSON struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Count       int    `json:"count"`
	WorkCount   int    `json:"work_count"`
	Cover       string `json:"cover,omitempty"`
	CoverMode   string `json:"cover_mode,omitempty"` // custom | work
	CoverWorkID int64  `json:"cover_work_id,omitempty"`
}

type folderFileJSON struct {
	FileID        int64  `json:"file_id"`
	WorkID        int64  `json:"work_id"`
	FileName      string `json:"file_name"`
	Title         string `json:"title"`
	Kind          string `json:"kind"`
	RelativePath  string `json:"relative_path"`
	PosterID      int64  `json:"poster_id,omitempty"`
	Poster        string `json:"poster,omitempty"`
	CoverShape    string `json:"cover_shape,omitempty"`
	Year          int64  `json:"year,omitempty"`
	DurationSec   int64  `json:"duration_sec,omitempty"`
	SeriesTitle   string `json:"series_title,omitempty"`
	EpisodeNumber int64  `json:"episode_number,omitempty"`
}

type folderSegmentJSON struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func (s *server) handleLibraryFolders(w http.ResponseWriter, r *http.Request) {
	libID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || libID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid library id")
		return
	}
	lib, err := s.q.GetLibrary(r.Context(), libID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	path, ok := normalizeFolderPath(r.URL.Query().Get("path"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid folder path")
		return
	}
	prefix := ""
	if path != "" {
		prefix = path + "/"
	}
	rows, err := s.db.QueryContext(r.Context(), `
SELECT mf.id, mf.work_id, mf.relative_path, mf.file_name, w.title, w.kind,
       COALESCE(w.year, 0),
       COALESCE(w.duration_sec, COALESCE((SELECT mf2.duration_sec FROM media_file mf2 WHERE mf2.work_id = w.id AND mf2.valid = 1 ORDER BY mf2.id LIMIT 1), 0), 0),
       COALESCE((SELECT i.id FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1),
                (SELECT i.id FROM image i JOIN work ew ON ew.id = i.work_id WHERE w.kind = 'episode' AND ew.series_id = w.series_id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0),
       COALESCE((SELECT i.width FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0),
       COALESCE((SELECT i.height FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0),
       COALESCE((SELECT sw.title FROM work sw WHERE sw.id = w.series_id), ''),
       COALESCE(w.episode_number, 0)
FROM media_file mf JOIN work w ON w.id = mf.work_id
WHERE mf.library_id = ? AND mf.valid = 1
ORDER BY mf.relative_path ASC`, libID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	type dirAcc struct {
		name  string
		count int
		works map[int64]struct{}
	}
	dirs := map[string]*dirAcc{}
	files := []folderFileJSON{}
	foundAny := false
	for rows.Next() {
		var fileID, workID int64
		var relPath, fileName, title, kind string
		var year, dur, posterID, posterW, posterH, epNum int64
		var seriesTitle string
		if err := rows.Scan(&fileID, &workID, &relPath, &fileName, &title, &kind,
			&year, &dur, &posterID, &posterW, &posterH, &seriesTitle, &epNum); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		rel := strings.TrimPrefix(strings.ReplaceAll(relPath, "\\", "/"), "/")
		if prefix != "" {
			if !strings.HasPrefix(rel, prefix) {
				continue
			}
			rel = strings.TrimPrefix(rel, prefix)
		}
		if rel == "" {
			continue
		}
		foundAny = true
		if i := strings.IndexByte(rel, '/'); i >= 0 {
			name := rel[:i]
			d := dirs[name]
			if d == nil {
				d = &dirAcc{name: name, works: map[int64]struct{}{}}
				dirs[name] = d
			}
			d.count++
			d.works[workID] = struct{}{}
		} else {
			files = append(files, folderFileJSON{
				FileID: fileID, WorkID: workID, FileName: fileName, Title: title, Kind: kind, RelativePath: relPath,
				PosterID: posterID, Poster: posterURL(posterID), CoverShape: coverShapeForImage(posterW, posterH, kind),
				Year: year, DurationSec: dur, SeriesTitle: seriesTitle, EpisodeNumber: epNum,
			})
		}
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !foundAny && path != "" {
		writeError(w, http.StatusNotFound, "folder not found")
		return
	}
	dirList := make([]folderDirJSON, 0, len(dirs))
	for _, d := range dirs {
		p := d.name
		if path != "" {
			p = path + "/" + d.name
		}
		dirList = append(dirList, folderDirJSON{Name: d.name, Path: p, Count: d.count, WorkCount: len(d.works)})
	}
	sort.Slice(dirList, func(i, j int) bool { return naming.CompareFolderNames(dirList[i].Name, dirList[j].Name) < 0 })
	sort.Slice(files, func(i, j int) bool { return files[i].FileName < files[j].FileName })
	if covers, cerr := s.loadFolderCovers(r.Context(), libID); cerr == nil {
		for i := range dirList {
			if row, ok := covers[dirList[i].Path]; ok {
				dirList[i].Cover, dirList[i].CoverMode = s.folderCoverURL(r.Context(), row)
				if dirList[i].CoverMode == "work" {
					dirList[i].CoverWorkID = row.WorkID
				}
			}
		}
	}
	segments := []folderSegmentJSON{}
	if path != "" {
		parts := strings.Split(path, "/")
		cur := ""
		for _, p := range parts {
			if cur == "" {
				cur = p
			} else {
				cur += "/" + p
			}
			segments = append(segments, folderSegmentJSON{Name: p, Path: cur})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"library_id": lib.ID, "library_name": lib.Name, "path": path,
		"segments": segments, "dirs": dirList, "files": files,
	})
}
