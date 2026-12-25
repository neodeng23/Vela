package scrape

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/neodeng23/Vela/core/model"
)

// PreviewField is one selectable field of a previewed scrape. Current and
// Proposed are JSON-friendly display values; applying uses the internal draft.
type PreviewField struct {
	Key      string `json:"key"`
	Current  any    `json:"current"`
	Proposed any    `json:"proposed"`
	Changed  bool   `json:"changed"`
}

// PreviewResult is an in-memory scrape preview. Call ApplyPreview with the
// selected field keys; the opaque selection is never serialized.
type PreviewResult struct {
	WorkID  int64          `json:"work_id"`
	Kind    Kind           `json:"kind"`
	Status  string         `json:"status"` // ok | not_found | skipped
	Message string         `json:"message,omitempty"`
	Sources []SourceResult `json:"sources"`
	Fields  []PreviewField `json:"fields"`

	sel *selection
	w   model.Work
}

// ErrUnknownSource / ErrUnknownPreviewField are returned by preview helpers.
var (
	ErrUnknownSource       = errors.New("unknown scrape source")
	ErrUnknownPreviewField = errors.New("unknown preview field")
	ErrEmptyPreview        = errors.New("no fields selected")
)

// Preview queries the configured route (or one explicit source / pasted URL)
// and returns per-field proposed values without writing the work.
func (s *Service) Preview(ctx context.Context, workID int64, sourceName, rawURL string) (*PreviewResult, error) {
	w, err := s.Q.GetWork(ctx, workID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	kind := classify(w)
	if kind == "" {
		return &PreviewResult{WorkID: workID, Status: "skipped", Message: "kind not supported by scrape yet: " + w.Kind, Fields: []PreviewField{}}, nil
	}
	var route []string
	rawURL = strings.TrimSpace(rawURL)
	sourceName = strings.TrimSpace(sourceName)
	switch {
	case rawURL != "":
		src, ok := sourceForURL(rawURL)
		if !ok {
			return nil, ErrUnsupportedURL
		}
		route = []string{src}
	case sourceName != "":
		if s.sources[sourceName] == nil {
			return nil, fmt.Errorf("%w: %s", ErrUnknownSource, sourceName)
		}
		route = []string{sourceName}
	default:
		route = s.Route(kind)
		if len(route) == 0 {
			return &PreviewResult{WorkID: workID, Kind: kind, Status: "skipped", Message: "no scrape source for kind " + string(kind), Fields: []PreviewField{}}, nil
		}
	}
	q := Query{Kind: kind, Number: w.JavNumber.String, Title: w.Title, Year: int(w.Year.Int64), URL: rawURL}
	res := &PreviewResult{WorkID: workID, Kind: kind, Fields: []PreviewField{}}
	var drafts []*Draft
	for _, name := range route {
		sc := s.sources[name]
		if sc == nil {
			continue
		}
		pol := sc.Policy()
		sr := SourceResult{Source: name}
		if cd, err := s.Q.GetSourceCooldown(ctx, name); err == nil && cd.Until > s.nowStr() {
			sr.Status = "skipped"
			sr.Error = "cooldown until " + cd.Until
			res.Sources = append(res.Sources, sr)
			continue
		}
		qctx := withRequestBudget(ctx, pol.MaxRequests)
		cands, err := sc.Search(qctx, q)
		if err != nil {
			sr.Status = "error"
			sr.Error = err.Error()
			var rl *RateLimitError
			if errors.As(err, &rl) {
				s.noteRefusal(ctx, name, pol, rl)
			}
			res.Sources = append(res.Sources, sr)
			continue
		}
		s.clearCooldown(ctx, name)
		cand, ok := pickCandidate(kind, q, cands)
		if !ok {
			sr.Status = "not_found"
			res.Sources = append(res.Sources, sr)
			continue
		}
		d, err := sc.Fetch(qctx, cand)
		if err != nil {
			sr.Status = "error"
			sr.Error = err.Error()
			var rl *RateLimitError
			if errors.As(err, &rl) {
				s.noteRefusal(ctx, name, pol, rl)
			}
			res.Sources = append(res.Sources, sr)
			continue
		}
		if d.Source == "" {
			d.Source = name
		}
		sr.Status = "ok"
		sr.ID = cand.ID
		sr.URL = d.URL
		res.Sources = append(res.Sources, sr)
		s.clearCooldown(ctx, name)
		drafts = append(drafts, d)
	}
	if len(drafts) == 0 {
		res.Status = "not_found"
		return res, nil
	}
	sel := s.settle(kind, route, drafts)
	res.Status = "ok"
	res.sel = sel
	res.w = w
	fields, err := s.previewFields(ctx, w, sel)
	if err != nil {
		return nil, err
	}
	res.Fields = fields
	return res, nil
}

func (s *Service) previewFields(ctx context.Context, w model.Work, sel *selection) ([]PreviewField, error) {
	keys := make([]string, 0, len(sel.values))
	for k := range sel.values {
		if k == "seasons" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]PreviewField, 0, len(keys))
	for _, k := range keys {
		cur, err := s.previewCurrent(ctx, w, k)
		if err != nil {
			return nil, err
		}
		prop := previewNormalize(k, sel.values[k])
		out = append(out, PreviewField{
			Key: k, Current: cur, Proposed: prop,
			Changed: !reflect.DeepEqual(cur, prop),
		})
	}
	return out, nil
}

func previewNormalize(key string, v any) any {
	switch key {
	case "actors":
		actors, _ := v.([]Actor)
		out := make([]string, 0, len(actors))
		for _, a := range actors {
			if a.Name != "" {
				out = append(out, a.Name)
			}
		}
		return out
	case "external_ids":
		if m, ok := v.(map[string]string); ok {
			return m
		}
		b, _ := json.Marshal(v)
		var m map[string]string
		_ = json.Unmarshal(b, &m)
		return m
	}
	return v
}

func (s *Service) previewCurrent(ctx context.Context, w model.Work, key string) (any, error) {
	switch key {
	case "title":
		return w.Title, nil
	case "original_title":
		return w.OriginalTitle.String, nil
	case "release_date":
		return w.ReleaseDate.String, nil
	case "end_date":
		return w.EndDate.String, nil
	case "duration_sec":
		return w.DurationSec.Int64, nil
	case "synopsis":
		return w.Synopsis.String, nil
	case "critic_rating":
		return w.CriticRating.Float64, nil
	case "tagline":
		return w.Tagline.String, nil
	case "official_rating":
		return w.OfficialRating.String, nil
	case "homepage_url":
		return w.HomepageUrl.String, nil
	case "status":
		return w.Status.String, nil
	case "imdb_id":
		return w.ImdbID.String, nil
	case "tmdb_id":
		return w.TmdbID.String, nil
	case "maker":
		return w.Maker.String, nil
	case "label":
		return w.Label.String, nil
	case "director":
		return w.Director.String, nil
	case "series_name":
		return w.SeriesName.String, nil
	case "genres":
		var v []string
		_ = json.Unmarshal([]byte(w.Genres.String), &v)
		if v == nil {
			v = []string{}
		}
		return v, nil
	case "production_companies":
		var v []string
		_ = json.Unmarshal([]byte(w.ProductionCompanies.String), &v)
		if v == nil {
			v = []string{}
		}
		return v, nil
	case "production_countries":
		var v []string
		_ = json.Unmarshal([]byte(w.ProductionCountries.String), &v)
		if v == nil {
			v = []string{}
		}
		return v, nil
	case "external_ids":
		m := map[string]string{}
		_ = json.Unmarshal([]byte(w.ExternalIds.String), &m)
		return m, nil
	case "actors":
		rows, err := s.Q.ListWorkPersons(ctx, w.ID)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(rows))
		for _, p := range rows {
			out = append(out, p.Name)
		}
		return out, nil
	case "tags":
		rows, err := s.Q.ListWorkTags(ctx, w.ID)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(rows))
		for _, t := range rows {
			out = append(out, t.Name)
		}
		return out, nil
	case "cover":
		imgs, err := s.Q.ListWorkImages(ctx, sql.NullInt64{Int64: w.ID, Valid: true})
		if err != nil {
			return nil, err
		}
		for _, im := range imgs {
			if im.Kind == "poster" {
				return "/image/" + fmt.Sprint(im.ID), nil
			}
		}
		return "", nil
	}
	return nil, nil
}

// ApplyPreview persists only the selected preview fields (field_owners are the
// scrape owners captured in the preview; other fields stay untouched).
func (s *Service) ApplyPreview(ctx context.Context, workID int64, pv *PreviewResult, fields []string) (*Result, error) {
	if pv == nil || pv.WorkID != workID || pv.sel == nil {
		return nil, ErrNotFound
	}
	if len(fields) == 0 {
		return nil, ErrEmptyPreview
	}
	vals := map[string]any{}
	owners := map[string]string{}
	selected := make([]string, 0, len(fields))
	seen := map[string]bool{}
	for _, k := range fields {
		if seen[k] {
			continue
		}
		seen[k] = true
		v, ok := pv.sel.values[k]
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrUnknownPreviewField, k)
		}
		vals[k] = v
		owners[k] = pv.sel.owners[k]
		selected = append(selected, k)
	}
	w, err := s.Q.GetWork(ctx, workID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := s.persist(ctx, w, pv.Kind, &selection{values: vals, owners: owners}); err != nil {
		return nil, err
	}
	sort.Strings(selected)
	res := &Result{WorkID: workID, Kind: pv.Kind, Status: "ok", Fields: selected, Owners: owners}
	return res, nil
}
