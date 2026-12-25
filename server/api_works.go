package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/scrape"
)

type personRefJSON struct {
	PersonID  int64  `json:"person_id"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	Character string `json:"character,omitempty"`
	Order     int64  `json:"order"`
}

type tagRefJSON struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Source string `json:"source,omitempty"`
}

type imageRefJSON struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Path      string `json:"path"`
	Width     int64  `json:"width,omitempty"`
	Height    int64  `json:"height,omitempty"`
	SourceURL string `json:"source_url,omitempty"`
	Source    string `json:"source,omitempty"`
}

type fileRefJSON struct {
	ID           int64  `json:"id"`
	LibraryID    int64  `json:"library_id"`
	FileKind     string `json:"file_kind"`
	RelativePath string `json:"relative_path"`
	FileName     string `json:"file_name"`
	SizeBytes    int64  `json:"size_bytes"`
	Valid        int64  `json:"valid"`
	Projection   string `json:"projection"`
}

type scrapeRecordJSON struct {
	Source    string `json:"source"`
	Status    string `json:"status"`
	SourceID  string `json:"source_id,omitempty"`
	SourceURL string `json:"source_url,omitempty"`
	Message   string `json:"message,omitempty"`
	ScrapedAt string `json:"scraped_at"`
}

type workDetailJSON struct {
	ID                  int64              `json:"id"`
	Kind                string             `json:"kind"`
	Title               string             `json:"title"`
	OriginalTitle       string             `json:"original_title,omitempty"`
	SortTitle           string             `json:"sort_title,omitempty"`
	Year                int64              `json:"year,omitempty"`
	ReleaseDate         string             `json:"release_date,omitempty"`
	EndDate             string             `json:"end_date,omitempty"`
	DurationSec         int64              `json:"duration_sec,omitempty"`
	Synopsis            string             `json:"synopsis,omitempty"`
	CriticRating        float64            `json:"critic_rating,omitempty"`
	Tagline             string             `json:"tagline,omitempty"`
	OfficialRating      string             `json:"official_rating,omitempty"`
	HomepageURL         string             `json:"homepage_url,omitempty"`
	Genres              json.RawMessage    `json:"genres,omitempty"`
	ProductionCompanies json.RawMessage    `json:"production_companies,omitempty"`
	ProductionCountries json.RawMessage    `json:"production_countries,omitempty"`
	Status              string             `json:"status,omitempty"`
	TMDBID              string             `json:"tmdb_id,omitempty"`
	IMDbID              string             `json:"imdb_id,omitempty"`
	ExternalIDs         json.RawMessage    `json:"external_ids,omitempty"`
	JavNumber           string             `json:"jav_number,omitempty"`
	Maker               string             `json:"maker,omitempty"`
	Label               string             `json:"label,omitempty"`
	Director            string             `json:"director,omitempty"`
	SeriesName          string             `json:"series_name,omitempty"`
	ReleaseFamily       string             `json:"release_family,omitempty"`
	CoverShape          string             `json:"cover_shape,omitempty"`
	IsDecoded           int64              `json:"is_decoded"`
	FieldOwners         json.RawMessage    `json:"field_owners,omitempty"`
	UpdatedAt           string             `json:"updated_at"`
	CreatedAt           string             `json:"created_at"`
	Persons             []personRefJSON    `json:"persons"`
	Tags                []tagRefJSON       `json:"tags"`
	Images              []imageRefJSON     `json:"images"`
	Files               []fileRefJSON      `json:"files"`
	ScrapeRecords       []scrapeRecordJSON `json:"scrape_records"`
	Progress            *progressJSON      `json:"progress,omitempty"`
}

type progressJSON struct {
	PositionSec         int64  `json:"position_sec"`
	DurationSec         int64  `json:"duration_sec"`
	Finished            bool   `json:"finished"`
	AudioStreamIndex    *int64 `json:"audio_stream_index,omitempty"`
	SubtitleStreamIndex *int64 `json:"subtitle_stream_index,omitempty"`
	UpdatedAt           string `json:"updated_at"`
}

func rawOrEmpty(s string) json.RawMessage {
	if s == "" || !json.Valid([]byte(s)) {
		return nil
	}
	return json.RawMessage(s)
}

func workToJSON(w model.Work) workDetailJSON {
	return workDetailJSON{
		ID: w.ID, Kind: w.Kind, Title: w.Title, OriginalTitle: w.OriginalTitle.String,
		SortTitle: w.SortTitle.String, Year: w.Year.Int64, ReleaseDate: w.ReleaseDate.String,
		EndDate: w.EndDate.String, DurationSec: w.DurationSec.Int64, Synopsis: w.Synopsis.String,
		CriticRating: w.CriticRating.Float64, Tagline: w.Tagline.String,
		OfficialRating: w.OfficialRating.String, HomepageURL: w.HomepageUrl.String,
		Genres: rawOrEmpty(w.Genres.String), ProductionCompanies: rawOrEmpty(w.ProductionCompanies.String),
		ProductionCountries: rawOrEmpty(w.ProductionCountries.String), Status: w.Status.String,
		TMDBID: w.TmdbID.String, IMDbID: w.ImdbID.String, ExternalIDs: rawOrEmpty(w.ExternalIds.String),
		JavNumber: w.JavNumber.String, Maker: w.Maker.String, Label: w.Label.String,
		Director: w.Director.String, SeriesName: w.SeriesName.String,
		ReleaseFamily: w.ReleaseFamily.String, CoverShape: coverShapeForKind(w.Kind),
		IsDecoded:   w.IsDecoded,
		FieldOwners: rawOrEmpty(w.FieldOwners), UpdatedAt: w.UpdatedAt, CreatedAt: w.CreatedAt,
		Persons: []personRefJSON{}, Tags: []tagRefJSON{}, Images: []imageRefJSON{},
		Files: []fileRefJSON{}, ScrapeRecords: []scrapeRecordJSON{},
	}
}

func (s *server) handleGetWork(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid work id")
		return
	}
	ctx := r.Context()
	wk, err := s.q.GetWork(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "work not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := workToJSON(wk)
	if pr, perr := s.q.GetPlayProgress(ctx, id); perr == nil {
		out.Progress = &progressJSON{
			PositionSec: pr.PositionSec, DurationSec: pr.DurationSec.Int64,
			Finished: pr.Finished != 0, UpdatedAt: pr.UpdatedAt,
		}
		if pr.AudioStreamIndex.Valid {
			v := pr.AudioStreamIndex.Int64
			out.Progress.AudioStreamIndex = &v
		}
		if pr.SubtitleStreamIndex.Valid {
			v := pr.SubtitleStreamIndex.Int64
			out.Progress.SubtitleStreamIndex = &v
		}
	}

	persons, err := s.q.ListWorkPersons(ctx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, p := range persons {
		out.Persons = append(out.Persons, personRefJSON{
			PersonID: p.PersonID, Name: p.Name, Role: p.Role,
			Character: p.CharacterName.String, Order: p.OrderIndex,
		})
	}
	tags, err := s.q.ListWorkTags(ctx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, t := range tags {
		out.Tags = append(out.Tags, tagRefJSON{ID: t.ID, Name: t.Name, Source: t.Source.String})
	}
	images, err := s.q.ListWorkImages(ctx, sql.NullInt64{Int64: id, Valid: true})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, im := range images {
		out.Images = append(out.Images, imageRefJSON{ID: im.ID, Kind: im.Kind, Path: im.Path, Width: im.Width.Int64, Height: im.Height.Int64, SourceURL: im.SourceUrl.String, Source: im.Source.String})
		if im.Kind == "poster" && im.Width.Int64 > 0 && im.Height.Int64 > 0 {
			out.CoverShape = coverShapeForImage(im.Width.Int64, im.Height.Int64, out.Kind)
		}
	}
	files, err := s.q.ListMediaFilesByWork(ctx, sql.NullInt64{Int64: id, Valid: true})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, f := range files {
		out.Files = append(out.Files, fileRefJSON{ID: f.ID, LibraryID: f.LibraryID, FileKind: f.FileKind, RelativePath: f.RelativePath, FileName: f.FileName, SizeBytes: f.SizeBytes, Valid: f.Valid, Projection: f.Projection})
	}
	records, err := s.q.ListScrapeRecordsByWork(ctx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, rc := range records {
		out.ScrapeRecords = append(out.ScrapeRecords, scrapeRecordJSON{
			Source: rc.Source, Status: rc.Status, SourceID: rc.SourceID.String,
			SourceURL: rc.SourceUrl.String, Message: rc.Message.String, ScrapedAt: rc.ScrapedAt,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleScrapeWork scrapes one work. An optional body {"url": "..."} turns it
// into a link scrape (a JavDB or JavBus work-page URL; only that source runs).
func (s *server) handleScrapeWork(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid work id")
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
	}
	var res *scrape.Result
	if req.URL != "" {
		res, err = s.scrapeService().ScrapeURL(r.Context(), id, req.URL)
	} else {
		res, err = s.scrapeService().Scrape(r.Context(), id)
	}
	switch {
	case errors.Is(err, scrape.ErrNotFound):
		writeError(w, http.StatusNotFound, "work not found")
		return
	case errors.Is(err, scrape.ErrUnsupportedURL):
		writeError(w, http.StatusBadRequest, "unsupported url: only javdb.com and javbus.com work pages")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}
