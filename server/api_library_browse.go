package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/naming"
)

// Library browsing hierarchy:
//   - /api/libraries/{id}/categories       top-level folder categories (mixed 影视 library)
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
	// Poster is the episode still (scraped from TMDB) when one exists.
	Poster string `json:"poster,omitempty"`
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
       COALESCE((SELECT mf.relative_path FROM media_file mf WHERE mf.work_id = ew.id AND mf.valid = 1 AND mf.file_kind = 'video' ORDER BY mf.id LIMIT 1), ''),
       COALESCE((SELECT i.id FROM image i WHERE i.work_id = ew.id AND i.kind IN ('still', 'poster') ORDER BY CASE i.kind WHEN 'still' THEN 0 ELSE 1 END, i.id LIMIT 1), 0)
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
		var posterID int64
		if err := rows.Scan(&ep.ID, &ep.Title, &ep.EpisodeNumber, &seasonID, &seasonNumber, &seasonName,
			&ep.DurationSec, &pos, &pdur, &finished, &ep.FileID, &ep.RelativePath, &posterID); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		ep.PositionSec = pos
		ep.ProgressDur = pdur
		ep.Finished = finished != 0
		if posterID > 0 {
			ep.Poster = posterURL(posterID)
		}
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
	Name             string `json:"name"`
	Path             string `json:"path"`
	Count            int    `json:"count"`
	WorkCount        int    `json:"work_count"`
	UnscrapableCount int    `json:"unscrapable_count,omitempty"`
	Cover            string `json:"cover,omitempty"`
	CoverMode        string `json:"cover_mode,omitempty"` // custom | work
	CoverWorkID      int64  `json:"cover_work_id,omitempty"`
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
	SizeBytes     int64  `json:"size_bytes,omitempty"`
	Width         int64  `json:"width,omitempty"`
	Height        int64  `json:"height,omitempty"`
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
	folderWhere := "mf.library_id = ? AND mf.valid = 1 AND (mf.file_kind = 'image' OR (mf.file_kind = 'video' AND w.id IS NOT NULL))"
	folderArgs := []any{libID}
	if prefix != "" {
		// Push the folder prefix into SQL so a subfolder request never loads the
		// whole library (with images a library can hold tens of thousands of
		// rows) nor evaluates the per-video scalar subqueries outside this folder.
		// A string range [prefix, prefix+U+10FFFF) is an exact, case-sensitive
		// prefix test (unlike LIKE/GLOB, no wildcard escaping needed).
		folderWhere += " AND mf.relative_path >= ? AND mf.relative_path < ?"
		folderArgs = append(folderArgs, prefix, prefix+"\U0010FFFF")
	}
	folderQuery := `
SELECT mf.id, COALESCE(mf.work_id, 0), mf.relative_path, mf.file_name,
       CASE WHEN mf.file_kind = 'image' THEN mf.file_name ELSE COALESCE(w.title, '') END,
       CASE WHEN mf.file_kind = 'image' THEN 'image' ELSE COALESCE(w.kind, '') END,
       COALESCE(w.year, 0),
       CASE WHEN mf.file_kind = 'image' THEN 0 ELSE
         COALESCE(w.duration_sec, COALESCE((SELECT mf2.duration_sec FROM media_file mf2 WHERE mf2.work_id = w.id AND mf2.valid = 1 ORDER BY mf2.id LIMIT 1), 0), 0) END,
       CASE WHEN mf.file_kind = 'image' THEN 0 ELSE
         COALESCE((SELECT i.id FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1),
                  (SELECT i.id FROM image i JOIN work ew ON ew.id = i.work_id WHERE w.kind = 'episode' AND ew.series_id = w.series_id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0) END,
       CASE WHEN mf.file_kind = 'image' THEN COALESCE(mf.width, 0) ELSE
         COALESCE((SELECT i.width FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0) END,
       CASE WHEN mf.file_kind = 'image' THEN COALESCE(mf.height, 0) ELSE
         COALESCE((SELECT i.height FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0) END,
       COALESCE(sw.title, ''),
       COALESCE(w.episode_number, 0),
       mf.size_bytes,
       CASE WHEN mf.file_kind = 'image' THEN 1 ELSE COALESCE(w.scrapable, 1) END,
       COALESCE(mf.pickcode, '')
FROM media_file mf
LEFT JOIN work w ON w.id = mf.work_id
LEFT JOIN work sw ON sw.id = w.series_id
WHERE ` + folderWhere + `
ORDER BY mf.relative_path ASC`
	rows, err := s.db.QueryContext(r.Context(), folderQuery, folderArgs...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	type dirAcc struct {
		name     string
		count    int
		works    map[int64]struct{}
		disabled map[int64]struct{}
	}
	dirs := map[string]*dirAcc{}
	files := []folderFileJSON{}
	imagePickcodes := []string{}
	foundAny := false
	for rows.Next() {
		var fileID, workID int64
		var relPath, fileName, title, kind string
		var year, dur, posterID, posterW, posterH, epNum, sizeBytes int64
		var seriesTitle string
		var scrapable int64
		var pickcode string
		if err := rows.Scan(&fileID, &workID, &relPath, &fileName, &title, &kind,
			&year, &dur, &posterID, &posterW, &posterH, &seriesTitle, &epNum, &sizeBytes, &scrapable, &pickcode); err != nil {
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
				d = &dirAcc{name: name, works: map[int64]struct{}{}, disabled: map[int64]struct{}{}}
				dirs[name] = d
			}
			d.count++
			if workID > 0 {
				d.works[workID] = struct{}{}
				if scrapable == 0 {
					d.disabled[workID] = struct{}{}
				}
			}
		} else {
			poster, posterIDOut := posterURL(posterID), posterID
			if kind == "image" {
				poster = fmt.Sprintf("/api/files/%d/image", fileID)
				posterIDOut = 0
				if pickcode != "" {
					imagePickcodes = append(imagePickcodes, pickcode)
				}
			}
			files = append(files, folderFileJSON{
				FileID: fileID, WorkID: workID, FileName: fileName, Title: title, Kind: kind, RelativePath: relPath,
				PosterID: posterIDOut, Poster: poster, CoverShape: coverShapeForImage(posterW, posterH, kind),
				Year: year, DurationSec: dur, SeriesTitle: seriesTitle, EpisodeNumber: epNum,
				SizeBytes: sizeBytes, Width: posterW, Height: posterH,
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
		dirList = append(dirList, folderDirJSON{Name: d.name, Path: p, Count: d.count, WorkCount: len(d.works), UnscrapableCount: len(d.disabled)})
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
	// 115 图库：这份目录里的图片 direct URL 提前按批量队列换好，缩略图请求直接命中缓存
	// （见 directURLBatcher：一张图一次 downurl 会把 115 打出 405 风控）。
	if lib.Source == "115" && len(imagePickcodes) > 0 {
		s.prefetch115DirectURLs(imagePickcodes)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"library_id": lib.ID, "library_name": lib.Name, "path": path,
		"segments": segments, "dirs": dirList, "files": files,
	})
}

type folderSearchHitJSON struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	CID   string `json:"cid,omitempty"`
	Count int    `json:"count"`
}

// handleLibraryFolderSearch searches folder names across a whole library
// (every folder holding at least one valid file), for the move dialog's
// all-library folder search. 115 folders carry their own cid (the files'
// parent_cid) so the dialog can jump straight into a hit.
func (s *server) handleLibraryFolderSearch(w http.ResponseWriter, r *http.Request) {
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
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if q == "" {
		writeError(w, http.StatusBadRequest, "q is required")
		return
	}
	limit := 30
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 {
		if v > 100 {
			v = 100
		}
		limit = v
	}
	rows, err := s.db.QueryContext(r.Context(), `
SELECT mf.relative_path, COALESCE(mf.parent_cid, '')
FROM media_file mf
WHERE mf.library_id = ? AND mf.valid = 1 AND mf.file_kind IN ('video', 'image')`, libID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	type folderAcc struct {
		cid   string
		count int
	}
	dirs := map[string]*folderAcc{}
	for rows.Next() {
		var rel, cid string
		if err := rows.Scan(&rel, &cid); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		rel = strings.TrimPrefix(strings.ReplaceAll(rel, "\\", "/"), "/")
		i := strings.LastIndexByte(rel, '/')
		if i <= 0 {
			continue
		}
		dir := rel[:i]
		a := dirs[dir]
		if a == nil {
			a = &folderAcc{}
			dirs[dir] = a
		}
		a.count++
		if a.cid == "" && cid != "" {
			a.cid = cid
		}
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	hits := make([]folderSearchHitJSON, 0, 16)
	for dir, a := range dirs {
		name := dir
		if i := strings.LastIndexByte(dir, '/'); i >= 0 {
			name = dir[i+1:]
		}
		if !strings.Contains(strings.ToLower(name), q) {
			continue
		}
		hits = append(hits, folderSearchHitJSON{Name: name, Path: dir, CID: a.cid, Count: a.count})
	}
	// exact folder-name match first, then folders with more files, then path.
	sort.SliceStable(hits, func(i, j int) bool {
		ei, ej := strings.ToLower(hits[i].Name) == q, strings.ToLower(hits[j].Name) == q
		if ei != ej {
			return ei
		}
		if hits[i].Count != hits[j].Count {
			return hits[i].Count > hits[j].Count
		}
		return hits[i].Path < hits[j].Path
	})
	total := len(hits)
	if len(hits) > limit {
		hits = hits[:limit]
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": hits, "total": total})
}

// POST /api/libraries/{id}/folder-scrapable {"path":"...", "scrapable": false}
//
// One-shot bulk toggle: flips work.scrapable for every work owning a valid
// video file under the folder (all depths). Episode files also flip their
// series work. It is not a folder-level lock — any work can be toggled back
// individually from its detail page.
func (s *server) handleFolderScrapable(w http.ResponseWriter, r *http.Request) {
	libID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || libID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid library id")
		return
	}
	var req struct {
		Path      string `json:"path"`
		Scrapable *bool  `json:"scrapable"`
	}
	if err := jsonDecoderBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Scrapable == nil {
		writeError(w, http.StatusBadRequest, "scrapable is required")
		return
	}
	if _, err := s.q.GetLibrary(r.Context(), libID); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}
	path, ok := normalizeFolderPath(req.Path)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid folder path")
		return
	}
	prefix := ""
	if path != "" {
		prefix = path + "/"
	}
	val := int64(0)
	if *req.Scrapable {
		val = 1
	}
	hi := prefix + "\U0010FFFF"
	res, err := s.db.ExecContext(r.Context(), `
UPDATE work SET scrapable = ?, updated_at = ?
WHERE id IN (
  SELECT mf.work_id FROM media_file mf
  WHERE mf.library_id = ? AND mf.valid = 1 AND mf.file_kind = 'video' AND mf.work_id IS NOT NULL
    AND mf.relative_path >= ? AND mf.relative_path < ?
  UNION
  SELECT ew.series_id FROM media_file mf JOIN work ew ON ew.id = mf.work_id
  WHERE mf.library_id = ? AND mf.valid = 1 AND mf.file_kind = 'video' AND ew.kind = 'episode' AND ew.series_id IS NOT NULL
    AND mf.relative_path >= ? AND mf.relative_path < ?
)`, val, model.Now(), libID, prefix, hi, libID, prefix, hi)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	n, _ := res.RowsAffected()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "works": n})
}
