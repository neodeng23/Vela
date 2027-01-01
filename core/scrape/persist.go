package scrape

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/neodeng23/Vela/core/imageinfo"
	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/personcat"
	"github.com/neodeng23/Vela/core/region"
)

func (s *Service) persist(ctx context.Context, w model.Work, kind Kind, sel *selection) error {
	owners := map[string]string{}
	if w.FieldOwners != "" {
		_ = json.Unmarshal([]byte(w.FieldOwners), &owners)
	}
	userOwned := func(field string) bool { return owners[field] == "user" }
	// TMDB id is unique across works. If another work already owns the scraped
	// TMDB entry: two series works for the same show (e.g. a season folder that
	// was once parsed as its own series) are folded into the existing series
	// and the scrape continues on it; any other collision is a clear error
	// instead of a raw UNIQUE constraint failure.
	if v, ok := sel.values["tmdb_id"]; ok && !userOwned("tmdb_id") {
		if tmdb, ok := v.(string); ok && tmdb != "" && tmdb != w.TmdbID.String {
			other, err := s.Q.GetWorkByTmdbID(ctx, sql.NullString{String: tmdb, Valid: true})
			switch {
			case err == nil && other.ID != w.ID:
				if w.Kind == "series" && other.Kind == "series" {
					if merr := s.mergeSeriesWork(ctx, w.ID, other.ID); merr != nil {
						return merr
					}
					reloaded, rerr := s.Q.GetWork(ctx, other.ID)
					if rerr != nil {
						return rerr
					}
					w = reloaded
					owners = map[string]string{}
					if w.FieldOwners != "" {
						_ = json.Unmarshal([]byte(w.FieldOwners), &owners)
					}
				} else {
					return fmt.Errorf("tmdb_id %s 已被作品 #%d 占用，无法重复绑定", tmdb, other.ID)
				}
			case err != nil && !errors.Is(err, sql.ErrNoRows):
				return err
			}
		}
	}
	val := func(field string) (any, bool) {
		if userOwned(field) {
			return nil, false
		}
		v, ok := sel.values[field]
		return v, ok
	}
	strval := func(field, cur string) string {
		if v, ok := val(field); ok {
			if sv, ok := v.(string); ok {
				return sv
			}
		}
		return cur
	}

	params := model.UpdateWorkScrapeParams{
		ID:                  w.ID,
		TmdbID:              w.TmdbID,
		ImdbID:              w.ImdbID,
		ExternalIds:         w.ExternalIds,
		Title:               strval("title", w.Title),
		OriginalTitle:       w.OriginalTitle,
		ReleaseDate:         w.ReleaseDate,
		Year:                w.Year,
		EndDate:             w.EndDate,
		DurationSec:         w.DurationSec,
		Synopsis:            w.Synopsis,
		CriticRating:        w.CriticRating,
		Tagline:             w.Tagline,
		OfficialRating:      w.OfficialRating,
		HomepageUrl:         w.HomepageUrl,
		ProductionCompanies: w.ProductionCompanies,
		ProductionCountries: w.ProductionCountries,
		Genres:              w.Genres,
		Status:              w.Status,
		Maker:               w.Maker,
		Label:               w.Label,
		Director:            w.Director,
		SeriesName:          w.SeriesName,
		UpdatedAt:           s.nowStr(),
	}
	if v, ok := val("original_title"); ok {
		params.OriginalTitle = nsStr(v.(string))
	}
	if v, ok := val("release_date"); ok {
		params.ReleaseDate = nsStr(v.(string))
	}
	if v, ok := val("end_date"); ok {
		params.EndDate = nsStr(v.(string))
	}
	if v, ok := val("duration_sec"); ok {
		params.DurationSec = sql.NullInt64{Int64: v.(int64), Valid: true}
	}
	if v, ok := val("synopsis"); ok {
		params.Synopsis = nsStr(v.(string))
	}
	if v, ok := val("critic_rating"); ok {
		params.CriticRating = sql.NullFloat64{Float64: v.(float64), Valid: true}
	}
	if v, ok := val("tagline"); ok {
		params.Tagline = nsStr(v.(string))
	}
	if v, ok := val("official_rating"); ok {
		params.OfficialRating = nsStr(v.(string))
	}
	if v, ok := val("homepage_url"); ok {
		params.HomepageUrl = nsStr(v.(string))
	}
	if v, ok := val("status"); ok {
		params.Status = nsStr(v.(string))
	}
	if v, ok := val("imdb_id"); ok {
		params.ImdbID = nsStr(v.(string))
	}
	if v, ok := val("tmdb_id"); ok {
		params.TmdbID = nsStr(v.(string))
	}
	if v, ok := val("external_ids"); ok {
		params.ExternalIds = nsStr(jsonString(v))
	}
	if v, ok := val("genres"); ok {
		params.Genres = nsStr(jsonString(v))
	}
	if v, ok := val("production_companies"); ok {
		params.ProductionCompanies = nsStr(jsonString(v))
	}
	if v, ok := val("production_countries"); ok {
		params.ProductionCountries = nsStr(jsonString(v))
	}
	if v, ok := val("maker"); ok {
		params.Maker = nsStr(v.(string))
	}
	if v, ok := val("label"); ok {
		params.Label = nsStr(v.(string))
	}
	if v, ok := val("director"); ok {
		params.Director = nsStr(v.(string))
	}
	if v, ok := val("series_name"); ok {
		params.SeriesName = nsStr(v.(string))
	}
	// year follows a scraped release date when the owner is not the user.
	if params.ReleaseDate.Valid && len(params.ReleaseDate.String) >= 4 && !userOwned("release_date") {
		var y int64
		if _, err := fmt.Sscanf(params.ReleaseDate.String[:4], "%d", &y); err == nil && y > 1800 {
			params.Year = sql.NullInt64{Int64: y, Valid: true}
		}
	}
	for field, owner := range sel.owners {
		if userOwned(field) {
			continue
		}
		owners[field] = owner
	}
	params.FieldOwners = jsonString(owners)
	// Content region for movies/series follows TMDB production countries once
	// (the column is only filled when still empty — never overrides a value).
	if (w.Kind == "movie" || w.Kind == "series") && w.Region == "" {
		if v, ok := val("production_countries"); ok {
			if raw := jsonString(v); region.FromCountriesJSON(raw) != region.Unknown {
				_ = s.Q.SetWorkRegion(ctx, model.SetWorkRegionParams{Region: region.FromCountriesJSON(raw), ID: w.ID})
			}
		}
	}
	if err := s.Q.UpdateWorkScrape(ctx, params); err != nil {
		return err
	}

	// series seasons: persist TMDB season name/overview/air date/episode count
	// and fill the local episode works from each season's episode list.
	if kind == KindSeries {
		if v, ok := val("seasons"); ok {
			if seasons, ok := v.([]Season); ok {
				for _, se := range seasons {
					if se.Number <= 0 {
						continue
					}
					_ = s.Q.UpdateSeasonMeta(ctx, model.UpdateSeasonMetaParams{
						Name:         nsStr(se.Name),
						Overview:     nsStr(se.Overview),
						AirDate:      nsStr(se.AirDate),
						EpisodeCount: sql.NullInt64{Int64: int64(se.EpisodeCount), Valid: se.EpisodeCount > 0},
						SeriesID:     w.ID,
						SeasonNumber: int64(se.Number),
					})
					s.persistSeriesEpisodes(ctx, w.ID, se, sel.owners["seasons"])
				}
			}
		}
	}

	// persons (user-edited cast is protected from scrape overwrite)
	if v, ok := val("actors"); ok && !userOwned("persons") {
		actors := v.([]Actor)
		if err := s.Q.DeleteWorkPersons(ctx, w.ID); err != nil {
			return err
		}
		actorCategory := personcat.ForScrapeKind(string(kind))
		if kind == KindMovie || kind == KindSeries {
			countriesRaw := w.ProductionCountries.String
			if cv, ok := val("production_countries"); ok {
				countriesRaw = jsonString(cv)
			}
			actorCategory = personcat.FromProductionCountriesJSON(countriesRaw)
		}
		for i, a := range actors {
			name := strings.TrimSpace(a.Name)
			if name == "" {
				continue
			}
			pid, err := s.ensurePerson(ctx, name, a.Gender, kind, actorCategory)
			if err != nil {
				return err
			}
			role := a.Role
			if role == "" {
				if a.Gender == "female" || (a.Gender == "" && kind != KindMovie && kind != KindSeries) {
					role = "actress"
				} else {
					role = "actor"
				}
			}
			if err := s.Q.InsertWorkPerson(ctx, model.InsertWorkPersonParams{
				WorkID: w.ID, PersonID: pid, Role: role,
				CharacterName: nsStr(a.Character), OrderIndex: int64(i),
			}); err != nil {
				return err
			}
		}
	}
	// 导演字段（javdb / javbus / dmm / r18dev 只给字符串）也记成一条 director
	// 署名，内容页才能显示可点的「导演」词条。没刮到导演或没这条署名 → 什么都不做。
	if !userOwned("persons") && !userOwned("director") {
		if dir := strings.TrimSpace(params.Director.String); dir != "" {
			dup := false
			if rows, lerr := s.Q.ListWorkPersons(ctx, w.ID); lerr == nil {
				for _, row := range rows {
					if row.Role == "director" && strings.EqualFold(strings.TrimSpace(row.Name), dir) {
						dup = true
						break
					}
				}
			}
			if !dup {
				dirCat := personcat.ForScrapeKind(string(kind))
				if kind == KindMovie || kind == KindSeries {
					dirCat = personcat.FromProductionCountriesJSON(params.ProductionCountries.String)
				}
				pid, perr := s.ensurePerson(ctx, dir, "", kind, dirCat)
				if perr != nil {
					slog.Warn("director person skipped", "work", w.ID, "err", perr)
				} else if ierr := s.Q.InsertWorkPerson(ctx, model.InsertWorkPersonParams{
					WorkID: w.ID, PersonID: pid, Role: "director", OrderIndex: 2000,
				}); ierr != nil {
					slog.Warn("director credit skipped", "work", w.ID, "err", ierr)
				}
			}
		}
	}

	// tags (scrape-sourced rows only; user tags survive)
	if v, ok := val("tags"); ok {
		tags := v.([]string)
		if err := s.Q.DeleteWorkTagsScrape(ctx, w.ID); err != nil {
			return err
		}
		owner := sel.owners["tags"]
		src := strings.TrimPrefix(owner, "scrape:")
		for _, t := range tags {
			tid, err := s.ensureTag(ctx, t, src)
			if err != nil {
				return err
			}
			if tid == 0 {
				continue
			}
			if err := s.Q.InsertWorkTag(ctx, model.InsertWorkTagParams{WorkID: w.ID, TagID: tid, Source: nsStr(owner)}); err != nil {
				return err
			}
		}
	}

	// poster
	if v, ok := val("cover"); ok {
		url := v.(string)
		if path, width, height, err := s.downloadImage(ctx, w.ID, "poster", url); err != nil {
			slog.Warn("scrape cover download failed", "work", w.ID, "err", err)
		} else {
			_ = s.Q.DeleteWorkScrapeImages(ctx, model.DeleteWorkScrapeImagesParams{
				WorkID: sql.NullInt64{Int64: w.ID, Valid: true}, Kind: "poster",
			})
			if _, err := s.Q.InsertImage(ctx, model.InsertImageParams{
				Kind: "poster", WorkID: sql.NullInt64{Int64: w.ID, Valid: true},
				Path: path, Width: sql.NullInt64{Int64: int64(width), Valid: width > 0},
				Height:    sql.NullInt64{Int64: int64(height), Valid: height > 0},
				SourceUrl: nsStr(url), Source: nsStr(sel.owners["cover"]),
				CreatedAt: s.nowStr(),
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// mergeSeriesWork folds the source series work into the target series work of
// the same show: seasons and episode works move over (a target season with
// the same number is reused), then the now-empty source series is removed.
func (s *Service) mergeSeriesWork(ctx context.Context, sourceID, targetID int64) error {
	if sourceID == targetID {
		return nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	type seasonRow struct {
		id     int64
		number int64
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, season_number FROM season WHERE series_id = ? ORDER BY season_number`, sourceID)
	if err != nil {
		return err
	}
	var seasons []seasonRow
	for rows.Next() {
		var r seasonRow
		if err := rows.Scan(&r.id, &r.number); err != nil {
			rows.Close()
			return err
		}
		seasons = append(seasons, r)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, sr := range seasons {
		var dstID int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM season WHERE series_id = ? AND season_number = ?`, targetID, sr.number).Scan(&dstID)
		if errors.Is(err, sql.ErrNoRows) {
			res, ierr := tx.ExecContext(ctx, `INSERT INTO season (series_id, season_number, name, overview, air_date, episode_count)
SELECT ?, season_number, name, overview, air_date, episode_count FROM season WHERE id = ?`, targetID, sr.id)
			if ierr != nil {
				return ierr
			}
			dstID, _ = res.LastInsertId()
		} else if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE work SET series_id = ?, season_id = ? WHERE series_id = ? AND season_id = ?`, targetID, dstID, sourceID, sr.id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE work SET series_id = ? WHERE series_id = ?`, targetID, sourceID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM season WHERE series_id = ?`, sourceID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM work WHERE id = ? AND kind = 'series'`, sourceID); err != nil {
		return err
	}
	return tx.Commit()
}

// persistSeriesEpisodes fills the local episode works of one season from the
// source's episode list (TMDB seasons/{n}): episode title, air date, synopsis,
// runtime and the still image. Episode numbers with no local episode work are
// ignored, and fields owned by the user (field_owners=user) stay untouched.
func (s *Service) persistSeriesEpisodes(ctx context.Context, seriesID int64, season Season, owner string) {
	if len(season.Episodes) == 0 || season.Number <= 0 {
		return
	}
	se, err := s.Q.GetSeason(ctx, model.GetSeasonParams{SeriesID: seriesID, SeasonNumber: int64(season.Number)})
	if err != nil {
		return // the library has no local season row for this season
	}
	for _, ep := range season.Episodes {
		if ep.Number <= 0 {
			continue
		}
		w, err := s.Q.GetEpisodeWork(ctx, model.GetEpisodeWorkParams{
			SeriesID:      sql.NullInt64{Int64: seriesID, Valid: true},
			SeasonID:      sql.NullInt64{Int64: se.ID, Valid: true},
			EpisodeNumber: sql.NullInt64{Int64: int64(ep.Number), Valid: true},
		})
		if err != nil {
			continue // no local episode work for this episode number
		}
		owners := map[string]string{}
		if w.FieldOwners != "" {
			_ = json.Unmarshal([]byte(w.FieldOwners), &owners)
		}
		userOwned := func(field string) bool { return owners[field] == "user" }
		params := model.UpdateEpisodeScrapeParams{
			Title: w.Title, AirDate: w.AirDate, Synopsis: w.Synopsis,
			DurationSec: w.DurationSec, FieldOwners: w.FieldOwners,
			UpdatedAt: s.nowStr(), ID: w.ID,
		}
		updated := false
		if ep.Title != "" && !userOwned("title") {
			params.Title = ep.Title
			owners["title"] = owner
			updated = true
		}
		if ep.AirDate != "" && !userOwned("air_date") {
			params.AirDate = nsStr(ep.AirDate)
			owners["air_date"] = owner
			updated = true
		}
		if ep.Overview != "" && !userOwned("synopsis") {
			params.Synopsis = nsStr(ep.Overview)
			owners["synopsis"] = owner
			updated = true
		}
		if ep.RuntimeSec > 0 && !userOwned("duration_sec") {
			params.DurationSec = sql.NullInt64{Int64: ep.RuntimeSec, Valid: true}
			owners["duration_sec"] = owner
			updated = true
		}
		if updated {
			params.FieldOwners = jsonString(owners)
			if err := s.Q.UpdateEpisodeScrape(ctx, params); err != nil {
				slog.Warn("episode scrape write failed", "work", w.ID, "err", err)
				continue
			}
		}
		if ep.StillURL != "" {
			s.persistEpisodeStill(ctx, w.ID, ep.StillURL, owner)
		}
	}
}

// persistEpisodeStill replaces an episode's scraped still with the source's
// still image (images/work_<id>/still.<ext> + image row kind='still').
func (s *Service) persistEpisodeStill(ctx context.Context, workID int64, url, owner string) {
	path, width, height, err := s.downloadImage(ctx, workID, "still", url)
	if err != nil {
		slog.Warn("scrape still download failed", "work", workID, "err", err)
		return
	}
	if err := s.Q.DeleteWorkScrapeImages(ctx, model.DeleteWorkScrapeImagesParams{
		WorkID: sql.NullInt64{Int64: workID, Valid: true}, Kind: "still",
	}); err != nil {
		slog.Warn("scrape still delete failed", "work", workID, "err", err)
		return
	}
	if _, err := s.Q.InsertImage(ctx, model.InsertImageParams{
		Kind: "still", WorkID: sql.NullInt64{Int64: workID, Valid: true},
		Path: path, Width: sql.NullInt64{Int64: int64(width), Valid: width > 0},
		Height:    sql.NullInt64{Int64: int64(height), Valid: height > 0},
		SourceUrl: nsStr(url), Source: nsStr(owner),
		CreatedAt: s.nowStr(),
	}); err != nil {
		slog.Warn("scrape still insert failed", "work", workID, "err", err)
	}
}

func (s *Service) ensurePerson(ctx context.Context, name, gender string, kind Kind, category string) (int64, error) {
	nn := normalizeName(name)
	// Identity lookup covers aliases and merged performers: a name that was
	// merged away (or recorded as an alias of another performer) resolves to
	// the surviving person instead of creating a duplicate.
	row, err := s.Q.GetPersonByIdentity(ctx, nn)
	if err == nil {
		if row.Category == "" && category != "" {
			_ = s.Q.SetPersonCategory(ctx, model.SetPersonCategoryParams{
				Category: category, UpdatedAt: s.nowStr(), ID: row.ID,
			})
		}
		return row.ID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	pk := "person"
	if kind != KindMovie && kind != KindSeries {
		pk = "jav_performer"
	}
	res, err := s.Q.CreatePerson(ctx, model.CreatePersonParams{
		Name: name, NormalizedName: nn, Kind: pk, Category: category,
		Gender: nsStr(gender), UpdatedAt: s.nowStr(), CreatedAt: s.nowStr(),
	})
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Service) ensureTag(ctx context.Context, name, source string) (int64, error) {
	nn := normalizeName(name)
	if nn == "" {
		return 0, nil
	}
	row, err := s.Q.GetTagByNormalizedName(ctx, nn)
	if err == nil {
		return row.ID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	res, err := s.Q.CreateTag(ctx, model.CreateTagParams{Name: strings.TrimSpace(name), NormalizedName: nn, Source: nsStr(source)})
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// downloadImage saves a scraped image under <dataDir>/images/work_<id>/<kind>.<ext>
// and returns the path relative to dataDir together with intrinsic dimensions.
func (s *Service) downloadImage(ctx context.Context, workID int64, kind, url string) (string, int, int, error) {
	if s.DataDir == "" || url == "" {
		return "", 0, 0, errors.New("no data dir or url")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", 0, 0, err
	}
	req.Header.Set("User-Agent", browserUA)
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return "", 0, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", 0, 0, fmt.Errorf("cover HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return "", 0, 0, err
	}
	if len(data) == 0 {
		return "", 0, 0, errors.New("empty cover")
	}
	width, height, _ := imageinfo.Dimensions(data)
	ext := ".jpg"
	if ct := resp.Header.Get("Content-Type"); strings.Contains(ct, "png") {
		ext = ".png"
	} else if strings.Contains(ct, "webp") {
		ext = ".webp"
	}
	rel := filepath.Join("images", fmt.Sprintf("work_%d", workID), kind+ext)
	full := filepath.Join(s.DataDir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", 0, 0, err
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		return "", 0, 0, err
	}
	return rel, width, height, nil
}
