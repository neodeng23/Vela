package scan

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/naming"
)

func (s *Scanner) matchWork(ctx context.Context, lib model.Library, p naming.Parsed) (workID sql.NullInt64, matched bool, parseErr, epRange string, epIDs []int64, err error) {
	switch p.Kind {
	case naming.KindJAV:
		if p.Number != "" {
			w, err := s.Q.GetWorkByJAVNumber(ctx, ns(p.Number))
			if errors.Is(err, sql.ErrNoRows) {
				fam := sql.NullString{}
				switch p.Family {
				case "fc2":
					fam = ns("fc2")
				case "western":
					fam = ns("western")
				case "amateur":
					fam = ns("amateur")
				case "uncensored":
					fam = ns("uncensored")
				}
				decoded := int64(0)
				if p.Edition == "leaked" || p.Edition == "uncensored" {
					decoded = 1
				}
				res, err := s.Q.CreateWork(ctx, model.CreateWorkParams{
					Kind:          "jav",
					JavNumber:     ns(p.Number),
					Title:         p.Number,
					ReleaseFamily: fam,
					IsDecoded:     decoded,
					Region:        lib.Region,
					CreatedAt:     s.nowStr(),
					UpdatedAt:     s.nowStr(),
				})
				if err != nil {
					return sql.NullInt64{}, false, "", "", nil, err
				}
				id, err := res.LastInsertId()
				if err != nil {
					return sql.NullInt64{}, false, "", "", nil, err
				}
				return sql.NullInt64{Int64: id, Valid: true}, true, "", "", nil, nil
			}
			if err != nil {
				return sql.NullInt64{}, false, "", "", nil, err
			}
			return sql.NullInt64{Int64: w.ID, Valid: true}, true, "", "", nil, nil
		}
		if p.Family == "western" && p.TitleGuess != "" {
			w, err := s.Q.FindWesternWorkByTitle(ctx, p.TitleGuess)
			if errors.Is(err, sql.ErrNoRows) {
				res, err := s.Q.CreateWork(ctx, model.CreateWorkParams{
					Kind:          "jav",
					Title:         p.TitleGuess,
					ReleaseFamily: ns("western"),
					Region:        lib.Region,
					CreatedAt:     s.nowStr(),
					UpdatedAt:     s.nowStr(),
				})
				if err != nil {
					return sql.NullInt64{}, false, "", "", nil, err
				}
				id, err := res.LastInsertId()
				if err != nil {
					return sql.NullInt64{}, false, "", "", nil, err
				}
				return sql.NullInt64{Int64: id, Valid: true}, true, "", "", nil, nil
			}
			if err != nil {
				return sql.NullInt64{}, false, "", "", nil, err
			}
			return sql.NullInt64{Int64: w.ID, Valid: true}, true, "", "", nil, nil
		}
		pe := p.Error
		if pe == "" {
			pe = naming.ErrNoNumber
		}
		return sql.NullInt64{}, false, pe, "", nil, nil

	case naming.KindEpisode:
		seriesID, err := s.ensureWork(ctx, "series", p.SeriesTitle, int64(p.Year), "", "series", lib.Region)
		if err != nil {
			return sql.NullInt64{}, false, "", "", nil, err
		}
		se, err := s.Q.GetSeason(ctx, model.GetSeasonParams{SeriesID: seriesID, SeasonNumber: int64(p.Season)})
		var seasonID int64
		if errors.Is(err, sql.ErrNoRows) {
			res, err := s.Q.CreateSeason(ctx, model.CreateSeasonParams{SeriesID: seriesID, SeasonNumber: int64(p.Season)})
			if err != nil {
				return sql.NullInt64{}, false, "", "", nil, err
			}
			seasonID, err = res.LastInsertId()
			if err != nil {
				return sql.NullInt64{}, false, "", "", nil, err
			}
		} else if err != nil {
			return sql.NullInt64{}, false, "", "", nil, err
		} else {
			seasonID = se.ID
		}

		end := p.Episode
		if p.EpisodeEnd > end {
			end = p.EpisodeEnd
		}
		for ep := p.Episode; ep <= end; ep++ {
			w, err := s.Q.GetEpisodeWork(ctx, model.GetEpisodeWorkParams{
				SeriesID:      sql.NullInt64{Int64: seriesID, Valid: true},
				SeasonID:      sql.NullInt64{Int64: seasonID, Valid: true},
				EpisodeNumber: sql.NullInt64{Int64: int64(ep), Valid: true},
			})
			if errors.Is(err, sql.ErrNoRows) {
				res, err := s.Q.CreateEpisodeWork(ctx, model.CreateEpisodeWorkParams{
					Title:         fmt.Sprintf("第%d集", ep),
					SeriesID:      sql.NullInt64{Int64: seriesID, Valid: true},
					SeasonID:      sql.NullInt64{Int64: seasonID, Valid: true},
					EpisodeNumber: sql.NullInt64{Int64: int64(ep), Valid: true},
					CreatedAt:     s.nowStr(),
					UpdatedAt:     s.nowStr(),
				})
				if err != nil {
					return sql.NullInt64{}, false, "", "", nil, err
				}
				id, err := res.LastInsertId()
				if err != nil {
					return sql.NullInt64{}, false, "", "", nil, err
				}
				epIDs = append(epIDs, id)
			} else if err != nil {
				return sql.NullInt64{}, false, "", "", nil, err
			} else {
				epIDs = append(epIDs, w.ID)
			}
		}
		if len(epIDs) > 1 {
			eps := make([]int, 0, len(epIDs))
			for ep := p.Episode; ep <= end; ep++ {
				eps = append(eps, ep)
			}
			b, _ := json.Marshal(eps)
			epRange = string(b)
		}
		return sql.NullInt64{Int64: epIDs[0], Valid: true}, true, "", epRange, epIDs, nil

	case naming.KindMovie:
		if p.TitleGuess == "" {
			return sql.NullInt64{}, false, naming.ErrParse, "", nil, nil
		}
		id, err := s.ensureWork(ctx, "movie", p.TitleGuess, int64(p.Year), "", "title", lib.Region)
		if err != nil {
			return sql.NullInt64{}, false, "", "", nil, err
		}
		return sql.NullInt64{Int64: id, Valid: true}, true, "", "", nil, nil
	}
	pe := p.Error
	if pe == "" {
		pe = naming.ErrParse
	}
	return sql.NullInt64{}, false, pe, "", nil, nil
}

// ensureWork finds a work by (kind, title[, year]) and creates it if missing.
// mode "series" tries title+year first, then title only (a file may or may not
// carry the year in its name); mode "title" matches title+year strictly
// (year 0 = unknown).
func (s *Scanner) ensureWork(ctx context.Context, kind, title string, year int64, family, mode, region string) (int64, error) {
	yearParam := sql.NullInt64{Int64: year, Valid: true}
	findExact := func() (model.Work, error) {
		return s.Q.FindWorkByKindTitleYear(ctx, model.FindWorkByKindTitleYearParams{Kind: kind, Title: title, Year: yearParam})
	}
	findTitleOnly := func() (model.Work, error) {
		return s.Q.FindWorkByKindTitle(ctx, model.FindWorkByKindTitleParams{Kind: kind, Title: title})
	}

	try := func(find func() (model.Work, error)) (int64, bool, error) {
		w, err := find()
		if err == nil {
			return w.ID, true, nil
		}
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, nil
		}
		return 0, false, err
	}

	if mode == "series" {
		if year > 0 {
			if id, ok, err := try(findExact); err != nil || ok {
				return id, err
			}
		}
		if id, ok, err := try(findTitleOnly); err != nil || ok {
			return id, err
		}
	} else if year > 0 {
		if id, ok, err := try(findExact); err != nil || ok {
			return id, err
		}
	} else {
		if id, ok, err := try(findTitleOnly); err != nil || ok {
			return id, err
		}
	}

	params := model.CreateWorkParams{
		Kind:      kind,
		Title:     title,
		Region:    region,
		CreatedAt: s.nowStr(),
		UpdatedAt: s.nowStr(),
	}
	if year > 0 {
		params.Year = sql.NullInt64{Int64: year, Valid: true}
	}
	if family != "" && family != "series" {
		params.ReleaseFamily = ns(family)
	}
	res, err := s.Q.CreateWork(ctx, params)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ---- sql.Null helpers ------------------------------------------------------

func ns(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

func nsInt(v int64) sql.NullInt64 {
	if v == 0 {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: v, Valid: true}
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// ---- move / rename continuity ---------------------------------------------

// rowFromMediaFile projects a full media_file row onto the shape the scan
// pipeline works with (the column list of ListMediaFilesByLibrary).
func rowFromMediaFile(f model.MediaFile) model.ListMediaFilesByLibraryRow {
	return model.ListMediaFilesByLibraryRow{
		ID: f.ID, LibraryID: f.LibraryID, WorkID: f.WorkID, FileKind: f.FileKind,
		Cid: f.Cid, Pickcode: f.Pickcode, ParentCid: f.ParentCid, MtimeNs: f.MtimeNs,
		Sha1: f.Sha1, SizeBytes: f.SizeBytes, RelativePath: f.RelativePath, FileName: f.FileName,
		ParsedNumber: f.ParsedNumber, Edition: f.Edition, ParseError: f.ParseError,
		MatchStatus: f.MatchStatus, EpisodeRange: f.EpisodeRange, Valid: f.Valid,
		ProbedAt: f.ProbedAt, ProbeError: f.ProbeError,
	}
}
