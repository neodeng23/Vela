package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/personcat"
	"github.com/neodeng23/Vela/core/scrape"
)

type personJSON struct {
	ID         int64    `json:"id"`
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Category   string   `json:"category,omitempty"`
	ImageID    int64    `json:"image_id,omitempty"`
	WorkCount  int64    `json:"work_count,omitempty"`
	Birthday   string   `json:"birthday,omitempty"`
	HeightCm   int64    `json:"height_cm,omitempty"`
	BustCm     int64    `json:"bust_cm,omitempty"`
	WaistCm    int64    `json:"waist_cm,omitempty"`
	HipsCm     int64    `json:"hips_cm,omitempty"`
	Cup        string   `json:"cup,omitempty"`
	Birthplace string   `json:"birthplace,omitempty"`
	DebutYear  int64    `json:"debut_year,omitempty"`
	Kana       string   `json:"kana,omitempty"`
	Romaji     string   `json:"romaji,omitempty"`
	BloodType  string   `json:"blood_type,omitempty"`
	Aliases    []string `json:"aliases,omitempty"`
	// ScrapeProfile tells the UI whether this person's category has a
	// performer-profile source (the 「抓取资料」 action).
	ScrapeProfile bool `json:"scrape_profile,omitempty"`
}

type tagJSON struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	WorkCount int64  `json:"work_count,omitempty"`
}

func queryLimit(r *http.Request, def, max int) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if n <= 0 {
		n = def
	}
	if n > max {
		n = max
	}
	return n
}

func (s *server) handleListPersons(w http.ResponseWriter, r *http.Request) {
	category := strings.TrimSpace(r.URL.Query().Get("category"))
	// "director" is a pseudo-category: people credited as director (work_person
	// role=director) across every actor category. Real categories stay the
	// person.category values.
	if category != "" && category != "director" && !personcat.Valid(category) {
		writeError(w, http.StatusBadRequest, "invalid category")
		return
	}
	sortKey := strings.TrimSpace(r.URL.Query().Get("sort"))
	if sortKey != "" && sortKey != "age" && sortKey != "cup" && sortKey != "height" {
		writeError(w, http.StatusBadRequest, "invalid sort")
		return
	}
	order := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("order")))
	if order != "asc" && order != "desc" {
		order = "asc"
	}
	var cupFilter map[string]bool
	if rawCups := strings.TrimSpace(r.URL.Query().Get("cup")); rawCups != "" {
		cupFilter = map[string]bool{}
		for _, part := range strings.Split(rawCups, ",") {
			if c := strings.ToUpper(strings.TrimSpace(part)); c != "" {
				cupFilter[c] = true
			}
		}
	}
	ctx := r.Context()
	var directorIDs map[int64]bool
	if category == "director" {
		directorIDs = map[int64]bool{}
		if drows, derr := s.db.QueryContext(ctx, `SELECT DISTINCT person_id FROM work_person WHERE role = 'director'`); derr == nil {
			for drows.Next() {
				var id int64
				if drows.Scan(&id) == nil {
					directorIDs[id] = true
				}
			}
			_ = drows.Close()
		}
	}
	inCategory := func(id int64, cat string) bool {
		if category == "director" {
			return directorIDs[id]
		}
		return category == "" || cat == category
	}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		rows, err := s.q.SearchPersons(ctx, model.SearchPersonsParams{Name: "%" + q + "%", Limit: int64(queryLimit(r, 50, 100))})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out := make([]personJSON, 0, len(rows))
		for _, row := range rows {
			if !inCategory(row.ID, row.Category) {
				continue
			}
			out = append(out, personJSON{
				ID: row.ID, Name: row.Name, Kind: row.Kind, Category: row.Category,
				ImageID: row.ImageID.Int64, WorkCount: row.WorkCount,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": out})
		return
	}
	// 全量取回再过滤/排序/截断（人不多，上限 2000 的类别列表需要完整数据才排得对）。
	rows, err := s.q.ListPersonsWithCounts(ctx, 20000)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	aliasMap := map[int64][]string{}
	if aliasRows, aerr := s.q.ListAllPersonAliases(ctx); aerr == nil {
		for _, a := range aliasRows {
			aliasMap[a.PersonID] = append(aliasMap[a.PersonID], a.Alias)
		}
	}
	out := make([]personJSON, 0, len(rows))
	for _, row := range rows {
		if !inCategory(row.ID, row.Category) {
			continue
		}
		if cupFilter != nil && !cupFilter[strings.ToUpper(strings.TrimSpace(row.Cup.String))] {
			continue
		}
		out = append(out, personJSON{
			ID: row.ID, Name: row.Name, Kind: row.Kind, Category: row.Category,
			ImageID: row.ImageID.Int64, WorkCount: row.WorkCount, Aliases: aliasMap[row.ID],
			Birthday: row.Birthday.String, HeightCm: row.HeightCm.Int64, Cup: row.Cup.String,
		})
	}
	if sortKey != "" {
		sortPersons(out, sortKey, order)
	}
	if limit := queryLimit(r, 200, 2000); len(out) > limit {
		out = out[:limit]
	}
	counts := map[string]int64{}
	if cr, cerr := s.q.CountPersonsByCategory(ctx); cerr == nil {
		for _, c := range cr {
			counts[c.Category] = c.Count
		}
	}
	// Pseudo-category count: people with a director credit (not exclusive with
	// the actor categories above, clients exclude it when summing the total).
	var directorCount int64
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT person_id) FROM work_person WHERE role = 'director'`).Scan(&directorCount)
	counts["director"] = directorCount
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "categories": counts})
}

// sortPersons orders the person list by a profile attribute. order=asc means
// 由小到大（年龄：年轻→年长；罩杯：A→…；身高：矮→高），desc 反向。没有该
// 属性（生日/罩杯/身高缺失）的人始终排在最后。
func sortPersons(list []personJSON, key, order string) {
	desc := order == "desc"
	rank := func(p personJSON) (string, bool) {
		switch key {
		case "age":
			b := strings.TrimSpace(p.Birthday)
			if b == "" {
				return "", false
			}
			// 生日越晚越年轻 → 取反，让「年轻」的字符串排在前面。
			return invertDate(b), true
		case "cup":
			c := strings.ToUpper(strings.TrimSpace(p.Cup))
			return c, c != ""
		case "height":
			if p.HeightCm <= 0 {
				return "", false
			}
			return fmt.Sprintf("%010d", p.HeightCm), true
		}
		return "", false
	}
	sort.SliceStable(list, func(i, j int) bool {
		ai, aok := rank(list[i])
		aj, jok := rank(list[j])
		if aok != jok {
			return aok
		}
		if !aok || ai == aj {
			return false
		}
		if desc {
			return ai > aj
		}
		return ai < aj
	})
}

// invertDate turns "1991-06-29" into a key that sorts descending by date with
// a plain ascending string compare (later birthdays sort first).
func invertDate(d string) string {
	// 只处理 YYYY-MM-DD / YYYY-MM / YYYY（来源数据是 ISO 日期或空）。
	b := []byte(d)
	out := make([]byte, 0, len(b))
	for _, c := range b {
		if c >= '0' && c <= '9' {
			out = append(out, '9'-c+'0')
		} else {
			out = append(out, c)
		}
	}
	return string(out)
}

// handleCreatePerson creates a person (or returns the existing one when the
// normalized name already resolves via name/alias). Used by the work edit
// form's actor picker to add a new actor on the spot.
func (s *server) handleCreatePerson(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string `json:"name"`
		Category string `json:"category"`
	}
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	category := strings.TrimSpace(req.Category)
	if category != "" && !personcat.Valid(category) {
		writeError(w, http.StatusBadRequest, "invalid category")
		return
	}
	ctx := r.Context()
	nn := scrape.NormalizeName(name)
	if nn == "" {
		writeError(w, http.StatusBadRequest, "name is invalid")
		return
	}
	if row, err := s.q.GetPersonByIdentity(ctx, nn); err == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"existing": true,
			"person":   personJSON{ID: row.ID, Name: row.Name, Kind: row.Kind, Category: row.Category, ImageID: row.ImageID.Int64},
		})
		return
	} else if !errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	kind := "person"
	if category == "japanese_adult" {
		kind = "jav_performer"
	}
	now := model.Now()
	res, err := s.q.CreatePerson(ctx, model.CreatePersonParams{
		Name: name, NormalizedName: nn, Kind: kind, Category: category,
		UpdatedAt: now, CreatedAt: now,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, http.StatusOK, map[string]any{
		"existing": false,
		"person":   personJSON{ID: id, Name: name, Kind: kind, Category: category},
	})
}

func (s *server) handleGetPerson(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid person id")
		return
	}
	row, err := s.q.GetPersonByID(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "person not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	aliases, _ := s.q.ListPersonAliases(r.Context(), id)
	writeJSON(w, http.StatusOK, personJSON{
		ID: row.ID, Name: row.Name, Kind: row.Kind, Category: row.Category, ImageID: row.ImageID.Int64,
		Birthday: row.Birthday.String, HeightCm: row.HeightCm.Int64, BustCm: row.BustCm.Int64,
		WaistCm: row.WaistCm.Int64, HipsCm: row.HipsCm.Int64, Cup: row.Cup.String,
		Birthplace: row.Birthplace.String, DebutYear: row.DebutYear.Int64,
		Kana: row.Kana.String, Romaji: row.Romaji.String, BloodType: row.BloodType.String,
		Aliases:       aliases,
		ScrapeProfile: scrape.PersonProfileAvailable(row.Category),
	})
}

// handleListTags lists tags with facet counts for the current browse context.
// It accepts the same filter query as GET /api/works (library / category /
// person_id / favorite / watched / search …) and counts, per tag, the works
// that match every filter except the tag dimension itself (tag_ids is OR over
// tags, so a tag's count is "how many works have this tag under the other
// active filters"). The numbers shown in the tag bar therefore always match
// what clicking the tag would list.
func (s *server) handleListTags(w http.ResponseWriter, r *http.Request) {
	limit := int64(queryLimit(r, 500, 5000))
	lq := workListQueryFromURL(r.URL.Query())
	lq.TagIDs = nil
	whereSQL, args := lq.Where()
	args = append(args, limit)
	rows, err := s.db.QueryContext(r.Context(), `
SELECT t.id, t.name, COUNT(DISTINCT wt.work_id) AS work_count
FROM work w
JOIN work_tag wt ON wt.work_id = w.id
JOIN tag t ON t.id = wt.tag_id
WHERE `+whereSQL+`
GROUP BY t.id ORDER BY work_count DESC, t.name LIMIT ?`, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	out := make([]tagJSON, 0, 256)
	for rows.Next() {
		var it tagJSON
		if err := rows.Scan(&it.ID, &it.Name, &it.WorkCount); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// makerFacetJSON is one row of GET /api/makers: a maker name plus how many
// works in the current filter scope carry it (used by the 片商 filter bar).
type makerFacetJSON struct {
	Name      string `json:"name"`
	WorkCount int64  `json:"work_count"`
}

// handleListMakers returns the 片商 (work.maker) facet for the content list:
// same filters as GET /api/works, minus the maker filter itself so every
// maker stays selectable once one is picked.
func (s *server) handleListMakers(w http.ResponseWriter, r *http.Request) {
	limit := int64(queryLimit(r, 500, 5000))
	lq := workListQueryFromURL(r.URL.Query())
	lq.Maker = ""
	whereSQL, args := lq.Where()
	args = append(args, limit)
	rows, err := s.db.QueryContext(r.Context(), `
SELECT w.maker, COUNT(DISTINCT w.id) AS work_count
FROM work w
WHERE `+whereSQL+` AND w.maker IS NOT NULL AND TRIM(w.maker) <> ''
GROUP BY w.maker ORDER BY work_count DESC, w.maker LIMIT ?`, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	out := make([]makerFacetJSON, 0, 64)
	for rows.Next() {
		var it makerFacetJSON
		if err := rows.Scan(&it.Name, &it.WorkCount); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

type workTagMutationRequest struct {
	Operation string `json:"operation"`
	Tag       string `json:"tag"`
}

// handleMutateWorkTag adds or removes one tag on a work
// (POST /api/works/{id}/tags {"operation":"add|remove","tag":"无码破解"}).
// Adding a tag that does not exist yet creates it; removing never deletes the
// tag row itself. Mirrors SakuraMedia's POST /movies/{number}/tags.
func (s *server) handleMutateWorkTag(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid work id")
		return
	}
	var req workTagMutationRequest
	if err := jsonDecoderBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	req.Operation = strings.ToLower(strings.TrimSpace(req.Operation))
	tagName := strings.TrimSpace(req.Tag)
	if req.Operation != "add" && req.Operation != "remove" {
		writeError(w, http.StatusBadRequest, "operation must be add or remove")
		return
	}
	if tagName == "" {
		writeError(w, http.StatusBadRequest, "tag is required")
		return
	}
	ctx := r.Context()
	if _, err := s.q.GetWork(ctx, id); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "work not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	norm := scrape.NormalizeName(tagName)
	tag, err := s.q.GetTagByNormalizedName(ctx, norm)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if req.Operation == "remove" {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "tag": tagName})
			return
		}
		res, cerr := s.q.CreateTag(ctx, model.CreateTagParams{
			Name: tagName, NormalizedName: norm, Source: sql.NullString{String: "user", Valid: true},
		})
		if cerr != nil {
			writeError(w, http.StatusInternalServerError, cerr.Error())
			return
		}
		newID, _ := res.LastInsertId()
		tag = model.Tag{ID: newID, Name: tagName, NormalizedName: norm, Source: sql.NullString{String: "user", Valid: true}}
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.Operation == "add" {
		if err := s.q.InsertWorkTag(ctx, model.InsertWorkTagParams{
			WorkID: id, TagID: tag.ID, Source: sql.NullString{String: "user", Valid: true},
		}); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else if err := s.q.DeleteWorkTag(ctx, model.DeleteWorkTagParams{WorkID: id, TagID: tag.ID}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "tag": tagName})
}

func (s *server) handleGetTag(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid tag id")
		return
	}
	row, err := s.q.GetTagByID(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "tag not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, tagJSON{ID: row.ID, Name: row.Name})
}

// workPatchRequest is a partial manual edit. Every set field becomes owned by
// "user" in field_owners so scrapers never overwrite it.
type workPatchRequest struct {
	Title         *string  `json:"title"`
	OriginalTitle *string  `json:"original_title"`
	Year          *int64   `json:"year"`
	ReleaseDate   *string  `json:"release_date"`
	Synopsis      *string  `json:"synopsis"`
	JavNumber     *string  `json:"jav_number"`
	Maker         *string  `json:"maker"`
	Label         *string  `json:"label"`
	Director      *string  `json:"director"`
	SeriesName    *string  `json:"series_name"`
	ReleaseFamily *string  `json:"release_family"`
	CriticRating  *float64 `json:"critic_rating"`
	IsFavorite    *bool    `json:"is_favorite"`
	IsWatched     *bool    `json:"is_watched"`
	UserRating    *int64   `json:"user_rating"`
	ClimaxCount   *int64   `json:"climax_count"`
	Scrapable     *bool    `json:"scrapable"`
	PersonIDs     *[]int64 `json:"person_ids"`
}

func nullStr(v string) sql.NullString {
	if v == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: v, Valid: true}
}

func (s *server) handlePatchWork(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid work id")
		return
	}
	var req workPatchRequest
	if err := jsonDecoderBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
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
	owners := map[string]string{}
	if wk.FieldOwners != "" {
		_ = json.Unmarshal([]byte(wk.FieldOwners), &owners)
	}
	changed := map[string]bool{}
	params := model.UpdateWorkManualParams{
		Title: wk.Title, OriginalTitle: wk.OriginalTitle,
		Year: wk.Year, ReleaseDate: wk.ReleaseDate, Synopsis: wk.Synopsis,
		JavNumber: wk.JavNumber, Maker: wk.Maker, Label: wk.Label,
		Director: wk.Director, SeriesName: wk.SeriesName,
		ReleaseFamily: wk.ReleaseFamily, CriticRating: wk.CriticRating,
		UpdatedAt: model.Now(), ID: id,
	}
	if req.Title != nil {
		v := strings.TrimSpace(*req.Title)
		if v == "" {
			writeError(w, http.StatusBadRequest, "title cannot be empty")
			return
		}
		params.Title = v
		changed["title"] = true
	}
	if req.OriginalTitle != nil {
		params.OriginalTitle = nullStr(strings.TrimSpace(*req.OriginalTitle))
		changed["original_title"] = true
	}
	if req.Year != nil {
		if *req.Year < 0 || *req.Year > 3000 {
			writeError(w, http.StatusBadRequest, "invalid year")
			return
		}
		if *req.Year == 0 {
			params.Year = sql.NullInt64{}
		} else {
			params.Year = sql.NullInt64{Int64: *req.Year, Valid: true}
		}
		changed["year"] = true
	}
	if req.ReleaseDate != nil {
		v := strings.TrimSpace(*req.ReleaseDate)
		if v != "" {
			if _, err := time.Parse("2006-01-02", v); err != nil {
				writeError(w, http.StatusBadRequest, "release_date must be YYYY-MM-DD")
				return
			}
		}
		params.ReleaseDate = nullStr(v)
		changed["release_date"] = true
	}
	if req.Synopsis != nil {
		params.Synopsis = nullStr(*req.Synopsis)
		changed["synopsis"] = true
	}
	if req.JavNumber != nil {
		params.JavNumber = nullStr(strings.TrimSpace(*req.JavNumber))
		changed["jav_number"] = true
	}
	if req.Maker != nil {
		params.Maker = nullStr(strings.TrimSpace(*req.Maker))
		changed["maker"] = true
	}
	if req.Label != nil {
		params.Label = nullStr(strings.TrimSpace(*req.Label))
		changed["label"] = true
	}
	if req.Director != nil {
		params.Director = nullStr(strings.TrimSpace(*req.Director))
		changed["director"] = true
	}
	if req.SeriesName != nil {
		params.SeriesName = nullStr(strings.TrimSpace(*req.SeriesName))
		changed["series_name"] = true
	}
	if req.ReleaseFamily != nil {
		v := strings.TrimSpace(*req.ReleaseFamily)
		switch v {
		case "", "censored", "amateur", "uncensored", "fc2", "western":
		default:
			writeError(w, http.StatusBadRequest, "invalid release_family")
			return
		}
		params.ReleaseFamily = nullStr(v)
		changed["release_family"] = true
	}
	if req.CriticRating != nil {
		if *req.CriticRating < 0 || *req.CriticRating > 10 {
			writeError(w, http.StatusBadRequest, "critic_rating must be 0-10")
			return
		}
		if *req.CriticRating == 0 {
			params.CriticRating = sql.NullFloat64{}
		} else {
			params.CriticRating = sql.NullFloat64{Float64: *req.CriticRating, Valid: true}
		}
		changed["critic_rating"] = true
	}
	if req.PersonIDs != nil {
		ids := make([]int64, 0, len(*req.PersonIDs))
		seen := map[int64]bool{}
		for _, pid := range *req.PersonIDs {
			if pid <= 0 || seen[pid] {
				continue
			}
			seen[pid] = true
			if _, perr := s.q.GetPersonByID(ctx, pid); errors.Is(perr, sql.ErrNoRows) {
				writeError(w, http.StatusBadRequest, "person not found: "+strconv.FormatInt(pid, 10))
				return
			} else if perr != nil {
				writeError(w, http.StatusInternalServerError, perr.Error())
				return
			}
			ids = append(ids, pid)
		}
		existing := map[int64]string{}
		if rows, lerr := s.q.ListWorkPersons(ctx, id); lerr == nil {
			for _, row := range rows {
				if row.Role == "actor" || row.Role == "actress" {
					existing[row.PersonID] = row.Role
				}
			}
		}
		if derr := s.q.DeleteWorkCast(ctx, id); derr != nil {
			writeError(w, http.StatusInternalServerError, derr.Error())
			return
		}
		defaultRole := "actor"
		if wk.Kind == "jav" {
			defaultRole = "actress"
		}
		for i, pid := range ids {
			role := existing[pid]
			if role == "" {
				role = defaultRole
			}
			if ierr := s.q.InsertWorkPerson(ctx, model.InsertWorkPersonParams{
				WorkID: id, PersonID: pid, Role: role, OrderIndex: int64(i),
			}); ierr != nil {
				writeError(w, http.StatusInternalServerError, ierr.Error())
				return
			}
		}
		changed["persons"] = true
	}
	// user dimensions (favorite / watched / user rating / climax count) live in
	// their own columns and are never scrape-managed, so they do not go into
	// field_owners.
	dims := model.UpdateWorkUserDimsParams{
		IsFavorite: wk.IsFavorite, IsWatched: wk.IsWatched, UserRating: wk.UserRating,
		ClimaxCount: wk.ClimaxCount, Scrapable: wk.Scrapable, UpdatedAt: model.Now(), ID: id,
	}
	dimsChanged := false
	if req.IsFavorite != nil {
		if *req.IsFavorite {
			dims.IsFavorite = 1
		} else {
			dims.IsFavorite = 0
		}
		dimsChanged = true
	}
	if req.IsWatched != nil {
		if *req.IsWatched {
			dims.IsWatched = 1
		} else {
			dims.IsWatched = 0
		}
		dimsChanged = true
	}
	if req.UserRating != nil {
		if *req.UserRating < 0 || *req.UserRating > 5 {
			writeError(w, http.StatusBadRequest, "user_rating must be 0-5 stars")
			return
		}
		dims.UserRating = sql.NullInt64{Int64: *req.UserRating, Valid: *req.UserRating > 0}
		dimsChanged = true
	}
	if req.ClimaxCount != nil {
		if *req.ClimaxCount < 0 || *req.ClimaxCount > 999 {
			writeError(w, http.StatusBadRequest, "climax_count must be 0-999")
			return
		}
		dims.ClimaxCount = sql.NullInt64{Int64: *req.ClimaxCount, Valid: *req.ClimaxCount > 0}
		dimsChanged = true
	}
	if req.Scrapable != nil {
		if *req.Scrapable {
			dims.Scrapable = 1
		} else {
			dims.Scrapable = 0
		}
		dimsChanged = true
	}
	if dimsChanged {
		if err := s.q.UpdateWorkUserDims(ctx, dims); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if len(changed) == 0 && !dimsChanged {
		writeError(w, http.StatusBadRequest, "no editable fields provided")
		return
	}
	if len(changed) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	for f := range changed {
		owners[f] = "user"
	}
	encoded, err := json.Marshal(owners)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	params.FieldOwners = string(encoded)
	if err := s.q.UpdateWorkManual(ctx, params); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user_fields": changed})
}

func (s *server) handlePatchProjection(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid file id")
		return
	}
	var req struct {
		Projection string `json:"projection"`
	}
	if err := jsonDecoderBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	switch req.Projection {
	case "flat", "equirect180", "equirect360", "stereo_sbs", "stereo_tb":
	default:
		writeError(w, http.StatusBadRequest, "invalid projection (flat|equirect180|equirect360|stereo_sbs|stereo_tb)")
		return
	}
	f, err := s.q.GetMediaFile(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && f.Valid == 0) {
		writeError(w, http.StatusNotFound, "media file not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.q.UpdateMediaFileProjection(r.Context(), model.UpdateMediaFileProjectionParams{
		Projection: req.Projection, ID: id,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "projection": req.Projection})
}

// handleBackup produces a consistent SQLite snapshot (VACUUM INTO) and streams
// it as a download named vela-backup-YYYYMMDD-HHMMSS.db.
func (s *server) handleBackup(w http.ResponseWriter, r *http.Request) {
	if s.dataDir == "" {
		writeError(w, http.StatusInternalServerError, "data dir unavailable")
		return
	}
	dir := filepath.Join(s.dataDir, "cache")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	stamp := time.Now().Format("20060102-150405")
	tmp := filepath.Join(dir, fmt.Sprintf("backup-%d.db", time.Now().UnixNano()))
	defer os.Remove(tmp)
	escaped := strings.ReplaceAll(tmp, "'", "''")
	if _, err := s.db.ExecContext(r.Context(), "VACUUM INTO '"+escaped+"'"); err != nil {
		writeError(w, http.StatusInternalServerError, "backup failed: "+err.Error())
		return
	}
	f, err := os.Open(tmp)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	name := "vela-backup-" + stamp + ".db"
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeContent(w, r, name, st.ModTime(), f)
}

type personPatchRequest struct {
	Category   *string   `json:"category"`
	Kana       *string   `json:"kana"`
	Romaji     *string   `json:"romaji"`
	Gender     *string   `json:"gender"`
	Birthday   *string   `json:"birthday"`
	HeightCm   *int64    `json:"height_cm"`
	BustCm     *int64    `json:"bust_cm"`
	WaistCm    *int64    `json:"waist_cm"`
	HipsCm     *int64    `json:"hips_cm"`
	Cup        *string   `json:"cup"`
	Birthplace *string   `json:"birthplace"`
	BloodType  *string   `json:"blood_type"`
	DebutYear  *int64    `json:"debut_year"`
	Aliases    *[]string `json:"aliases"`
}

// handlePatchPerson updates manual person fields (category + the 9 profile
// fields) and optionally replaces the alias list; every touched field is
// marked user-owned so automatic scraping never overwrites it.
func (s *server) handlePatchPerson(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid person id")
		return
	}
	var req personPatchRequest
	if err := jsonDecoderBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	hasProfile := req.Kana != nil || req.Romaji != nil || req.Gender != nil || req.Birthday != nil ||
		req.HeightCm != nil || req.BustCm != nil || req.WaistCm != nil || req.HipsCm != nil ||
		req.Cup != nil || req.Birthplace != nil || req.BloodType != nil || req.DebutYear != nil
	if req.Category == nil && !hasProfile && req.Aliases == nil {
		writeError(w, http.StatusBadRequest, "no editable fields provided")
		return
	}
	ctx := r.Context()
	p, err := s.q.GetPersonRaw(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && p.MergedInto.Valid) {
		writeError(w, http.StatusNotFound, "person not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	owners := map[string]string{}
	if p.FieldOwners != "" {
		_ = json.Unmarshal([]byte(p.FieldOwners), &owners)
	}
	now := model.Now()
	resp := map[string]any{"ok": true}
	if req.Category != nil {
		cat := strings.TrimSpace(*req.Category)
		if !personcat.Valid(cat) {
			writeError(w, http.StatusBadRequest, "invalid category")
			return
		}
		if err := s.q.SetPersonCategory(ctx, model.SetPersonCategoryParams{Category: cat, UpdatedAt: now, ID: id}); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		owners["category"] = "user"
		resp["category"] = cat
	}
	if hasProfile {
		str := func(v *string, cur sql.NullString) sql.NullString {
			if v == nil {
				return cur
			}
			s := strings.TrimSpace(*v)
			if s == "" {
				return sql.NullString{}
			}
			return sql.NullString{String: s, Valid: true}
		}
		num := func(v *int64, cur sql.NullInt64) sql.NullInt64 {
			if v == nil {
				return cur
			}
			if *v <= 0 {
				return sql.NullInt64{}
			}
			return sql.NullInt64{Int64: *v, Valid: true}
		}
		if req.Birthday != nil {
			b := strings.TrimSpace(*req.Birthday)
			if b != "" {
				if _, err := time.Parse("2006-01-02", b); err != nil {
					writeError(w, http.StatusBadRequest, "birthday must be YYYY-MM-DD")
					return
				}
			}
		}
		params := model.UpdatePersonProfileParams{
			Kana: str(req.Kana, p.Kana), Romaji: str(req.Romaji, p.Romaji), Gender: str(req.Gender, p.Gender),
			Birthday: str(req.Birthday, p.Birthday), HeightCm: num(req.HeightCm, p.HeightCm),
			BustCm: num(req.BustCm, p.BustCm), WaistCm: num(req.WaistCm, p.WaistCm), HipsCm: num(req.HipsCm, p.HipsCm),
			Cup: str(req.Cup, p.Cup), Birthplace: str(req.Birthplace, p.Birthplace), BloodType: str(req.BloodType, p.BloodType),
			DebutYear: num(req.DebutYear, p.DebutYear), UpdatedAt: now, ID: id,
		}
		if err := s.q.UpdatePersonProfile(ctx, params); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		for field, touched := range map[string]bool{
			"kana": req.Kana != nil, "romaji": req.Romaji != nil, "gender": req.Gender != nil,
			"birthday": req.Birthday != nil, "height_cm": req.HeightCm != nil, "bust_cm": req.BustCm != nil,
			"waist_cm": req.WaistCm != nil, "hips_cm": req.HipsCm != nil, "cup": req.Cup != nil,
			"birthplace": req.Birthplace != nil, "blood_type": req.BloodType != nil, "debut_year": req.DebutYear != nil,
		} {
			if touched {
				owners[field] = "user"
			}
		}
	}
	if req.Aliases != nil {
		if err := s.q.DeletePersonAliases(ctx, id); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		seen := map[string]bool{p.NormalizedName: true}
		for _, a := range *req.Aliases {
			alias := strings.TrimSpace(a)
			na := scrape.NormalizeName(alias)
			if alias == "" || na == "" || seen[na] {
				continue
			}
			seen[na] = true
			if err := s.q.InsertPersonAlias(ctx, model.InsertPersonAliasParams{
				PersonID: id, Alias: alias, NormalizedAlias: na, Source: "user",
			}); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
		}
	}
	encoded, _ := json.Marshal(owners)
	if err := s.q.SetPersonOwners(ctx, model.SetPersonOwnersParams{FieldOwners: string(encoded), UpdatedAt: now, ID: id}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
