package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/region"
)

var validLibraryKinds = map[string]bool{
	"jav": true, "jav_western": true, "jav_fc2": true, "mixed": true, "movie": true, "series": true,
}

type libraryJSON struct {
	ID             int64           `json:"id"`
	Name           string          `json:"name"`
	Kind           string          `json:"kind"`
	Source         string          `json:"source"`
	RootCid        string          `json:"root_cid,omitempty"`
	RootPath       string          `json:"root_path,omitempty"`
	ScanSettings   json.RawMessage `json:"scan_settings,omitempty"`
	Visibility     string          `json:"visibility"`
	Region         string          `json:"region,omitempty"`
	RegionLabel    string          `json:"region_label,omitempty"`
	CreatedAt      string          `json:"created_at"`
	VideoCount     int64           `json:"video_count"`
	MatchedCount   int64           `json:"matched_count"`
	UnmatchedCount int64           `json:"unmatched_count"`
	// NextScheduledAt is when the interval scheduler will run next (anchor +
	// interval, RFC3339 UTC); empty when the schedule is off.
	NextScheduledAt string `json:"next_scheduled_at,omitempty"`
}

func rawJSON(s string) json.RawMessage {
	if s == "" || !json.Valid([]byte(s)) {
		return json.RawMessage("{}")
	}
	return json.RawMessage(s)
}

func libraryJSONFromStats(r model.ListLibrariesWithStatsRow) libraryJSON {
	return libraryJSON{
		ID: r.ID, Name: r.Name, Kind: r.Kind, Source: r.Source,
		Region: r.Region, RegionLabel: region.Label(r.Region),
		RootCid: r.RootCid.String, RootPath: r.RootPath.String,
		ScanSettings: rawJSON(r.ScanSettings), Visibility: r.Visibility, CreatedAt: r.CreatedAt,
		VideoCount: r.VideoCount, MatchedCount: r.MatchedCount, UnmatchedCount: r.UnmatchedCount,
	}
}

func libraryJSONFromModel(l model.Library) libraryJSON {
	return libraryJSON{
		ID: l.ID, Name: l.Name, Kind: l.Kind, Source: l.Source,
		RootCid: l.RootCid.String, RootPath: l.RootPath.String,
		ScanSettings: rawJSON(l.ScanSettings), Visibility: l.Visibility, CreatedAt: l.CreatedAt,
	}
}

// nextScheduledAt returns when the interval scheduler will run the library
// next (anchor + scan_interval_minutes, RFC3339 UTC), or "" when the schedule
// is off or has no anchor yet.
func (s *server) nextScheduledAt(ctx context.Context, libID int64, scanSettings string) string {
	cfg := parseScanConfig(scanSettings)
	if cfg.ScanIntervalMinutes <= 0 {
		return ""
	}
	anchor, ok := s.scanAutoAnchor(ctx, libID)
	if !ok {
		return ""
	}
	return anchor.Add(time.Duration(cfg.ScanIntervalMinutes) * time.Minute).UTC().Format(time.RFC3339)
}

func (s *server) handleListLibraries(w http.ResponseWriter, r *http.Request) {
	rows, err := s.q.ListLibrariesWithStats(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]libraryJSON, 0, len(rows))
	for _, row := range rows {
		item := libraryJSONFromStats(row)
		item.NextScheduledAt = s.nextScheduledAt(r.Context(), row.ID, row.ScanSettings)
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

type createLibraryRequest struct {
	Name         string          `json:"name"`
	Kind         string          `json:"kind"`
	Source       string          `json:"source"`
	RootCid      string          `json:"root_cid"`
	RootPath     string          `json:"root_path"`
	ScanSettings json.RawMessage `json:"scan_settings"`
	Visibility   string          `json:"visibility"`
	Region       string          `json:"region"`
}

func (s *server) handleCreateLibrary(w http.ResponseWriter, r *http.Request) {
	var req createLibraryRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Name == "" || !validLibraryKinds[req.Kind] {
		writeError(w, http.StatusBadRequest, "name and a valid kind are required")
		return
	}
	switch req.Source {
	case "115":
		if req.RootCid == "" || req.RootPath != "" {
			writeError(w, http.StatusBadRequest, "source=115 requires root_cid only")
			return
		}
	case "local":
		if req.RootPath == "" || req.RootCid != "" {
			writeError(w, http.StatusBadRequest, "source=local requires root_path only")
			return
		}
	default:
		writeError(w, http.StatusBadRequest, "source must be 115 or local")
		return
	}
	scanSettings := "{}"
	if len(req.ScanSettings) > 0 && string(req.ScanSettings) != "null" {
		if !json.Valid(req.ScanSettings) {
			writeError(w, http.StatusBadRequest, "scan_settings is not valid JSON")
			return
		}
		scanSettings = string(req.ScanSettings)
	}
	visibility := req.Visibility
	if visibility == "" {
		visibility = "all"
	}
	if !region.Valid(req.Region) {
		writeError(w, http.StatusBadRequest, "invalid region")
		return
	}
	ctx := r.Context()
	res, err := s.q.CreateLibrary(ctx, model.CreateLibraryParams{
		Name: req.Name, Kind: req.Kind, Source: req.Source,
		RootCid: nsStr(req.RootCid), RootPath: nsStr(req.RootPath),
		ScanSettings: scanSettings, Visibility: visibility, Region: req.Region, CreatedAt: model.Now(),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	lib, err := s.q.GetLibrary(ctx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if cfg := parseScanConfig(scanSettings); cfg.ScanIntervalMinutes > 0 {
		// Countdown starts at creation: first scheduled run one interval later.
		s.setScanAutoAnchor(ctx, id, time.Now())
	}
	out := libraryJSONFromModel(lib)
	out.NextScheduledAt = s.nextScheduledAt(ctx, id, scanSettings)
	writeJSON(w, http.StatusCreated, out)
}

type unmatchedItem struct {
	ID           int64  `json:"id"`
	LibraryID    int64  `json:"library_id"`
	LibraryName  string `json:"library_name"`
	RelativePath string `json:"relative_path"`
	FileName     string `json:"file_name"`
	SizeBytes    int64  `json:"size_bytes"`
	ParsedNumber string `json:"parsed_number,omitempty"`
	ParseError   string `json:"parse_error,omitempty"`
}

func (s *server) handleUnmatched(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 100
	if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 && v <= 500 {
		limit = v
	}
	offset := 0
	if v, err := strconv.Atoi(q.Get("offset")); err == nil && v > 0 {
		offset = v
	}
	ctx := r.Context()
	var items []unmatchedItem
	if libStr := q.Get("library_id"); libStr != "" && libStr != "all" {
		libID, err := strconv.ParseInt(libStr, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid library_id")
			return
		}
		rows, err := s.q.ListUnmatchedByLibrary(ctx, model.ListUnmatchedByLibraryParams{LibraryID: libID, Limit: int64(limit), Offset: int64(offset)})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, row := range rows {
			items = append(items, unmatchedItem{
				ID: row.ID, LibraryID: row.LibraryID, LibraryName: row.LibraryName,
				RelativePath: row.RelativePath, FileName: row.FileName, SizeBytes: row.SizeBytes,
				ParsedNumber: row.ParsedNumber.String, ParseError: row.ParseError.String,
			})
		}
	} else {
		rows, err := s.q.ListUnmatched(ctx, model.ListUnmatchedParams{Limit: int64(limit), Offset: int64(offset)})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, row := range rows {
			items = append(items, unmatchedItem{
				ID: row.ID, LibraryID: row.LibraryID, LibraryName: row.LibraryName,
				RelativePath: row.RelativePath, FileName: row.FileName, SizeBytes: row.SizeBytes,
				ParsedNumber: row.ParsedNumber.String, ParseError: row.ParseError.String,
			})
		}
	}
	if items == nil {
		items = []unmatchedItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "limit": limit, "offset": offset})
}

func nsStr(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

var _ = errors.Is
