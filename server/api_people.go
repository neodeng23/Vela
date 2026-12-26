package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/scrape"
)

type gfriendsEntry struct {
	Category string
	File     string
	Display  string
	URL      string
	Rank     int
}

type gfriendsIndex struct {
	byName map[string][]gfriendsEntry // normalized display stem -> entries (best first)
}

var gfriendsRawBase = "https://raw.githubusercontent.com/gfriends/gfriends/master/Content/"

var gfriendsIndexURL = "https://raw.githubusercontent.com/gfriends/gfriends/master/Filetree.json"

const gfriendsIndexMaxBytes = 32 << 20

var gfriendsIndexMu sync.Mutex

var gfriendsRankOrder = "0123456789abcdefghijklmnopqrstuvwxyz"

func personNorm(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		switch r {
		case ' ', '\t', '\n', '\r', '\u3000', '\u00a0':
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (s *server) gfriendsIndexPath(ctx context.Context) string {
	if v, err := s.q.GetSetting(ctx, "gfriends.index_path"); err == nil && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	if s.dataDir == "" {
		return ""
	}
	return filepath.Join(s.dataDir, "gfriends", "gfriends-filetree.json")
}

// downloadGfriendsIndex fetches the Gfriends filetree into the data directory
// (on Windows: <tool dir>\data\gfriends\). It is only called when the index
// file is missing; an operator-supplied gfriends.index_path still wins.
func (s *server) downloadGfriendsIndex(ctx context.Context, path string) error {
	gfriendsIndexMu.Lock()
	defer gfriendsIndexMu.Unlock()
	if st, err := os.Stat(path); err == nil && !st.IsDir() && st.Size() > 0 {
		return nil
	}
	reqCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, gfriendsIndexURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("gfriends index HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, gfriendsIndexMaxBytes+1))
	if err != nil {
		return err
	}
	if len(raw) > gfriendsIndexMaxBytes {
		return errors.New("gfriends index too large")
	}
	var doc struct {
		Content map[string]map[string]string `json:"Content"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || len(doc.Content) == 0 {
		return errors.New("gfriends index is not valid Filetree.json")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (s *server) loadGfriendsIndex(ctx context.Context) (*gfriendsIndex, error) {
	p := s.gfriendsIndexPath(ctx)
	if p == "" {
		return nil, errors.New("gfriends index not found")
	}
	raw, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		if err := s.downloadGfriendsIndex(ctx, p); err != nil {
			return nil, fmt.Errorf("download gfriends index: %w", err)
		}
		raw, err = os.ReadFile(p)
	}
	if err != nil {
		return nil, err
	}
	var doc struct {
		Content map[string]map[string]string `json:"Content"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse gfriends index: %w", err)
	}
	idx := &gfriendsIndex{byName: map[string][]gfriendsEntry{}}
	for category, items := range doc.Content {
		rank := len(gfriendsRankOrder)
		if category != "" {
			if i := strings.IndexByte(gfriendsRankOrder, strings.ToLower(category[:1])[0]); i >= 0 {
				rank = i
			}
		}
		for displayKey, stored := range items {
			stem := strings.TrimSuffix(displayKey, path.Ext(displayKey))
			nameNorm := personNorm(stem)
			stored = strings.SplitN(stored, "?", 2)[0]
			if nameNorm == "" || stored == "" {
				continue
			}
			e := gfriendsEntry{
				Category: category, File: stored, Display: displayKey, Rank: rank,
				URL: gfriendsRawBase + url.PathEscape(category) + "/" + url.PathEscape(stored),
			}
			idx.byName[nameNorm] = append(idx.byName[nameNorm], e)
		}
	}
	for k := range idx.byName {
		list := idx.byName[k]
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Rank != list[j].Rank {
				return list[i].Rank < list[j].Rank
			}
			if list[i].Category != list[j].Category {
				return list[i].Category < list[j].Category
			}
			return list[i].File < list[j].File
		})
		idx.byName[k] = list
	}
	return idx, nil
}

func (s *server) personKeys(ctx context.Context, p model.Person) []string {
	keys := []string{}
	seen := map[string]bool{}
	add := func(v string) {
		k := personNorm(v)
		if k != "" && !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	add(p.Name)
	add(p.Kana.String)
	add(p.Romaji.String)
	if rows, err := s.q.ListAllPersonAliases(ctx); err == nil {
		for _, a := range rows {
			if a.PersonID == p.ID {
				add(a.Alias)
			}
		}
	}
	return keys
}

func (s *server) handlePersonGfriends(w http.ResponseWriter, r *http.Request) {
	id, err := strconvParseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid person id")
		return
	}
	p, err := s.q.GetPersonRaw(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "person not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	idx, err := s.loadGfriendsIndex(r.Context())
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	keys := s.personKeys(r.Context(), p)
	seen := map[string]bool{}
	items := []map[string]any{}
	for _, k := range keys {
		for _, e := range idx.byName[k] {
			u := e.Category + "/" + e.File
			if seen[u] {
				continue
			}
			seen[u] = true
			items = append(items, map[string]any{
				"category": e.Category, "file": e.File, "display": e.Display, "url": e.URL,
			})
			if len(items) >= 24 {
				break
			}
		}
		if len(items) >= 24 {
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"person_id": id, "items": items})
}

func levenshtein(a, b string) int {
	ar, br := []rune(a), []rune(b)
	if len(ar) == 0 {
		return len(br)
	}
	if len(br) == 0 {
		return len(ar)
	}
	prev := make([]int, len(br)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		cur := make([]int, len(br)+1)
		cur[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			m := prev[j] + 1
			if cur[j-1]+1 < m {
				m = cur[j-1] + 1
			}
			if prev[j-1]+cost < m {
				m = prev[j-1] + cost
			}
			cur[j] = m
		}
		prev = cur
	}
	return prev[len(br)]
}

type mergeCandidate struct {
	Person  personJSON `json:"person"`
	Score   int        `json:"score"`
	Reasons []string   `json:"reasons"`
}

func (s *server) handlePersonMergeCandidates(w http.ResponseWriter, r *http.Request) {
	id, err := strconvParseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid person id")
		return
	}
	ctx := r.Context()
	me, err := s.q.GetPersonRaw(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "person not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	persons, err := s.q.ListActivePersonsRaw(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	counts := map[int64]int64{}
	if rows, err := s.q.ListPersonsWithCounts(ctx, 5000); err == nil {
		for _, row := range rows {
			counts[row.ID] = row.WorkCount
		}
	}
	aliases := map[int64][]string{}
	if rows, err := s.q.ListAllPersonAliases(ctx); err == nil {
		for _, a := range rows {
			aliases[a.PersonID] = append(aliases[a.PersonID], a.Alias)
		}
	}
	keysOf := func(p model.Person) []string {
		keys := []string{}
		seen := map[string]bool{}
		add := func(v string) {
			k := personNorm(v)
			if k != "" && !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
		add(p.Name)
		add(p.Kana.String)
		add(p.Romaji.String)
		for _, a := range aliases[p.ID] {
			add(a)
		}
		return keys
	}
	idx, _ := s.loadGfriendsIndex(ctx)
	storedSets := map[string]map[string]bool{}
	if idx != nil {
		for k, list := range idx.byName {
			set := map[string]bool{}
			for _, e := range list {
				set[strings.ToLower(e.File)] = true
			}
			storedSets[k] = set
		}
	}
	myKeys := keysOf(me)
	myStored := map[string]bool{}
	for _, k := range myKeys {
		for f := range storedSets[k] {
			myStored[f] = true
		}
	}
	dismissed := map[int64]bool{}
	if rows, err := s.q.ListPersonDismissals(ctx, model.ListPersonDismissalsParams{PersonA: id, PersonB: id}); err == nil {
		for _, d := range rows {
			if d.PersonA == id {
				dismissed[d.PersonB] = true
			} else {
				dismissed[d.PersonA] = true
			}
		}
	}
	myName := personNorm(me.Name)
	cands := []mergeCandidate{}
	for _, p := range persons {
		if p.ID == me.ID || dismissed[p.ID] {
			continue
		}
		score := 0
		reasons := []string{}
		if len(myStored) > 0 {
			theirStored := map[string]bool{}
			for _, k := range keysOf(p) {
				for f := range storedSets[k] {
					theirStored[f] = true
				}
			}
			shared := false
			for f := range theirStored {
				if myStored[f] {
					shared = true
					break
				}
			}
			if shared {
				score += 4
				reasons = append(reasons, "gfriends_alias")
			}
		}
		// 名字相似只在同分类之间比较：跨分类（如 Julia 与 Julian Assange）
		// 的前缀/子串巧合不算候选；生日相同只是加分项，不能单独成为候选。
		sameCat := samePersonCategoryFamily(me.Category, p.Category)
		bdaySame := me.Birthday.Valid && me.Birthday.String != "" && p.Birthday.Valid && me.Birthday.String == p.Birthday.String
		theirName := personNorm(p.Name)
		if sameCat && myName != "" && theirName != "" {
			minLen := len([]rune(myName))
			if l := len([]rune(theirName)); l < minLen {
				minLen = l
			}
			similar := false
			switch {
			case myName == theirName:
				similar = true
			case minLen >= 4 && (strings.HasPrefix(myName, theirName) || strings.HasSuffix(myName, theirName) ||
				strings.HasPrefix(theirName, myName) || strings.HasSuffix(theirName, myName)):
				similar = true
			case minLen >= 3 && levenshtein(myName, theirName) <= 1 && bdaySame:
				// 3 字名只差一个字（如 愛/爱 简繁异体）噪声很大（梁家辉/张家辉），
				// 只有同生日时才认作同一人候选。
				similar = true
			default:
				lim := 0
				if minLen >= 8 {
					lim = 2
				} else if minLen >= 4 {
					lim = 1
				}
				if lim > 0 && levenshtein(myName, theirName) <= lim {
					similar = true
				}
			}
			if similar {
				score += 2
				reasons = append(reasons, "similar_name")
			}
		}
		if score > 0 && bdaySame {
			score += 1
			reasons = append(reasons, "same_birthday")
		}
		if score == 0 {
			continue
		}
		cands = append(cands, mergeCandidate{
			Person: personJSON{ID: p.ID, Name: p.Name, Kind: p.Kind, Category: p.Category, ImageID: p.ImageID.Int64, WorkCount: counts[p.ID]},
			Score:  score, Reasons: reasons,
		})
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].Score != cands[j].Score {
			return cands[i].Score > cands[j].Score
		}
		return cands[i].Person.WorkCount > cands[j].Person.WorkCount
	})
	if len(cands) > 30 {
		cands = cands[:30]
	}
	writeJSON(w, http.StatusOK, map[string]any{"person_id": id, "items": cands})
}

// handlePersonDismissCandidate records that two persons are NOT the same
// performer, so they stop showing up as merge candidates in both directions.
func (s *server) handlePersonDismissCandidate(w http.ResponseWriter, r *http.Request) {
	id, err := strconvParseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid person id")
		return
	}
	var req struct {
		OtherID int64 `json:"other_id"`
	}
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.OtherID <= 0 || req.OtherID == id {
		writeError(w, http.StatusBadRequest, "other_id must be a distinct positive id")
		return
	}
	ctx := r.Context()
	for _, pid := range []int64{id, req.OtherID} {
		if _, err := s.q.GetPersonRaw(ctx, pid); errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "person not found")
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	a, b := id, req.OtherID
	if a > b {
		a, b = b, a
	}
	if err := s.q.InsertPersonDismissal(ctx, model.InsertPersonDismissalParams{PersonA: a, PersonB: b, CreatedAt: model.Now()}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// samePersonCategoryFamily 判断两位演员是否属于同一类目（空类目视为兼容；
// western 与 western_adult 同属欧美，允许比较）。
func samePersonCategoryFamily(a, b string) bool {
	if a == "" || b == "" || a == b {
		return true
	}
	western := func(s string) bool { return s == "western" || s == "western_adult" }
	return western(a) && western(b)
}

func mergeNullStr(dst, src sql.NullString) sql.NullString {
	if dst.Valid && dst.String != "" {
		return dst
	}
	if src.Valid && src.String != "" {
		return src
	}
	return dst
}

func mergeNullInt(dst, src sql.NullInt64) sql.NullInt64 {
	if dst.Valid {
		return dst
	}
	return src
}

func (s *server) handlePersonMerge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SourceID int64 `json:"source_id"`
		TargetID int64 `json:"target_id"`
	}
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.SourceID <= 0 || req.TargetID <= 0 || req.SourceID == req.TargetID {
		writeError(w, http.StatusBadRequest, "source_id and target_id must be distinct positive ids")
		return
	}
	ctx := r.Context()
	src, err := s.q.GetPersonRaw(ctx, req.SourceID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "source person not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	dst, err := s.q.GetPersonRaw(ctx, req.TargetID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "target person not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if src.MergedInto.Valid || dst.MergedInto.Valid {
		writeError(w, http.StatusConflict, "person is already merged")
		return
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer tx.Rollback()
	q := s.q.WithTx(tx)
	now := model.Now()
	steps := []func() error{
		func() error {
			return q.DeleteConflictingAliases(ctx, model.DeleteConflictingAliasesParams{PersonID: req.TargetID, PersonID_2: req.SourceID})
		},
		func() error {
			return q.MovePersonAliases(ctx, model.MovePersonAliasesParams{
				PersonID: req.TargetID, Source: fmt.Sprintf("merge:%d", req.SourceID), PersonID_2: req.SourceID,
			})
		},
		func() error {
			// Keep the merged name as an alias of the surviving person so later
			// scrapes/imports that still use the old name land on the target.
			if src.NormalizedName == "" || src.NormalizedName == dst.NormalizedName {
				return nil
			}
			return q.InsertPersonAlias(ctx, model.InsertPersonAliasParams{
				PersonID: req.TargetID, Alias: src.Name, NormalizedAlias: src.NormalizedName,
				Source: fmt.Sprintf("merge:%d", req.SourceID),
			})
		},
		func() error {
			return q.MergeWorkPersonRows(ctx, model.MergeWorkPersonRowsParams{PersonID: req.TargetID, PersonID_2: req.SourceID})
		},
		func() error { return q.DeleteWorkPersonsByPerson(ctx, req.SourceID) },
		func() error {
			return q.MovePersonImages(ctx, model.MovePersonImagesParams{
				PersonID:   sql.NullInt64{Int64: req.TargetID, Valid: true},
				PersonID_2: sql.NullInt64{Int64: req.SourceID, Valid: true},
			})
		},
		func() error {
			return q.UpdatePersonProfile(ctx, model.UpdatePersonProfileParams{
				Kana: mergeNullStr(dst.Kana, src.Kana), Romaji: mergeNullStr(dst.Romaji, src.Romaji),
				Gender: mergeNullStr(dst.Gender, src.Gender), Birthday: mergeNullStr(dst.Birthday, src.Birthday),
				HeightCm: mergeNullInt(dst.HeightCm, src.HeightCm), BustCm: mergeNullInt(dst.BustCm, src.BustCm),
				WaistCm: mergeNullInt(dst.WaistCm, src.WaistCm), HipsCm: mergeNullInt(dst.HipsCm, src.HipsCm),
				Cup: mergeNullStr(dst.Cup, src.Cup), Birthplace: mergeNullStr(dst.Birthplace, src.Birthplace),
				BloodType: mergeNullStr(dst.BloodType, src.BloodType), DebutYear: mergeNullInt(dst.DebutYear, src.DebutYear),
				UpdatedAt: now, ID: req.TargetID,
			})
		},
		func() error {
			if !dst.ImageID.Valid && src.ImageID.Valid {
				return q.SetPersonImage(ctx, model.SetPersonImageParams{ImageID: src.ImageID, UpdatedAt: now, ID: req.TargetID})
			}
			return nil
		},
		func() error {
			return q.DeletePersonDismissals(ctx, model.DeletePersonDismissalsParams{PersonA: req.SourceID, PersonB: req.SourceID})
		},
		func() error {
			return q.SetPersonMergedInto(ctx, model.SetPersonMergedIntoParams{
				MergedInto: sql.NullInt64{Int64: req.TargetID, Valid: true}, UpdatedAt: now, ID: req.SourceID,
			})
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "target_id": req.TargetID, "merged_source_id": req.SourceID,
	})
}

func strconvParseID(s string) (int64, error) {
	var id int64
	_, err := fmt.Sscanf(s, "%d", &id)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid id")
	}
	return id, nil
}

// handlePersonScrapeProfile runs the performer-profile scrape for one person
// (Peach's performer-info flow: babepedia profile page -> profile fields and
// aliases). Only western / western_adult persons have a performer-profile
// source; other categories answer status=skipped.
func (s *server) handlePersonScrapeProfile(w http.ResponseWriter, r *http.Request) {
	id, err := strconvParseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid person id")
		return
	}
	res, err := s.scrapeService().ScrapePerson(r.Context(), id)
	if errors.Is(err, scrape.ErrNotFound) {
		writeError(w, http.StatusNotFound, "person not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}
