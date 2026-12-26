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
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/imageinfo"
	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/personcat"
	"github.com/neodeng23/Vela/core/portrait"
)

// PersonSource fetches a performer profile by name, mirroring Peach's flow
// (the performer's own page on an external profile site). Sources bring
// their own Policy, HTTP client and host slot just like work sources.
type PersonSource interface {
	Name() string
	Policy() Policy
	FetchPerson(ctx context.Context, q PersonQuery) (*PersonDraft, error)
}

// PersonQuery is the lookup input for a performer-profile source.
type PersonQuery struct {
	Name    string
	Aliases []string
	URL     string // optional explicit profile page URL
}

// PersonDraft is one performer profile as returned by a PersonSource.
type PersonDraft struct {
	Source      string
	SourceID    string
	URL         string
	MatchedName string

	BirthDate   string // YYYY-MM-DD
	HeightCm    int64
	BustCm      int64
	WaistCm     int64
	HipCm       int64
	Cup         string
	Birthplace  string
	BloodType   string
	Kana        string
	Romaji      string
	DebutYear   int64
	Aliases     []string
	PortraitURL string // primary portrait on the profile page (avatar candidate)
	// PortraitHeadCrop marks sources whose portrait is a full-length / glamour
	// shot (babepedia): the avatar install crops it to a head-and-shoulders
	// square instead of storing the whole photo.
	PortraitHeadCrop bool
}

// PersonResult reports one performer-profile scrape.
type PersonResult struct {
	PersonID    int64    `json:"person_id"`
	Status      string   `json:"status"` // ok | not_found | skipped | error
	Source      string   `json:"source,omitempty"`
	Fields      []string `json:"fields,omitempty"`
	Error       string   `json:"error,omitempty"`
	URL         string   `json:"url,omitempty"`
	PortraitURL string   `json:"portrait_url,omitempty"`
}

// personRoutesByCategory decides which performer-profile sources a person
// category uses. Western performers use Babepedia (Peach's western source);
// Japanese adult performers use JavBus's star directory; the remaining
// categories have no performer-profile source yet (skipped).
var personRoutesByCategory = map[string][]string{
	personcat.Western:       {"babepedia"},
	personcat.WesternAdult:  {"babepedia"},
	personcat.JapaneseAdult: {"javbus"},
}

// PersonProfileAvailable reports whether a person category has a registered
// performer-profile route (the UI shows the 「抓取资料」 action only then).
func PersonProfileAvailable(category string) bool {
	return len(personRoutesByCategory[category]) > 0
}

// SetPersonSource registers a performer-profile source (tests inject fakes).
func (s *Service) SetPersonSource(ps PersonSource) {
	if s.personSources == nil {
		s.personSources = map[string]PersonSource{}
	}
	s.personSources[ps.Name()] = ps
}

// PersonSource returns one registered performer-profile source (nil when unknown).
func (s *Service) PersonSource(name string) PersonSource { return s.personSources[name] }

// ScrapePerson runs the performer-profile pipeline for one person: pick the
// sources by the person's category, fetch the profile (with the source's own
// pacing and cooldown), then persist the returned fields and aliases.
func (s *Service) ScrapePerson(ctx context.Context, personID int64) (*PersonResult, error) {
	p, err := s.Q.GetPersonRaw(ctx, personID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	res := &PersonResult{PersonID: personID}
	route := personRoutesByCategory[p.Category]
	if len(route) == 0 {
		res.Status = "skipped"
		res.Error = "no performer-profile source for category " + p.Category
		return res, nil
	}
	aliases := s.personAliases(ctx, personID)

	var draft *PersonDraft
	var lastErr string
	skipped := false
	for _, name := range route {
		ps := s.personSources[name]
		if ps == nil {
			continue
		}
		pol := ps.Policy()
		if cd, err := s.Q.GetSourceCooldown(ctx, name); err == nil && cd.Until > s.nowStr() {
			skipped = true
			lastErr = "cooldown until " + cd.Until
			continue
		}
		qctx := withRequestBudget(ctx, pol.MaxRequests)
		d, err := ps.FetchPerson(qctx, PersonQuery{Name: p.Name, Aliases: aliases})
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				lastErr = "not found"
				continue
			}
			var rl *RateLimitError
			if errors.As(err, &rl) {
				s.noteRefusal(ctx, name, pol, rl)
			}
			lastErr = err.Error()
			continue
		}
		s.clearCooldown(ctx, name)
		if d.Source == "" {
			d.Source = name
		}
		draft = d
		res.Source = name
		break
	}
	if draft == nil {
		if skipped {
			res.Status = "skipped"
		} else if lastErr == "not found" {
			res.Status = "not_found"
		} else {
			res.Status = "error"
			res.Error = lastErr
		}
		return res, nil
	}
	fields, err := s.persistPersonProfile(ctx, p, draft, "scrape:"+res.Source)
	if err != nil {
		return nil, err
	}
	if draft.PortraitURL != "" {
		ok, perr := s.installPersonPortrait(ctx, p.ID, draft.PortraitURL, "scrape:"+res.Source, draft.PortraitHeadCrop)
		if perr != nil {
			slog.Warn("person portrait install failed", "person", p.ID, "err", perr)
		} else if ok {
			fields = append(fields, "avatar")
		}
	}
	res.Status = "ok"
	res.Fields = fields
	res.URL = draft.URL
	res.PortraitURL = draft.PortraitURL
	return res, nil
}

// installPersonPortrait downloads the source's portrait as the person's avatar
// when the person has no avatar yet (a manual avatar / override is never
// replaced). Returns true when a new avatar image was installed.
func (s *Service) installPersonPortrait(ctx context.Context, personID int64, url, owner string, headCrop bool) (bool, error) {
	if url == "" || s.DataDir == "" {
		return false, nil
	}
	p, err := s.Q.GetPersonRaw(ctx, personID)
	if err != nil {
		return false, err
	}
	if p.ImageID.Valid || p.ImageOverrideID.Valid {
		return false, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", browserUA)
	client := s.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("portrait HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return false, err
	}
	if len(data) == 0 {
		return false, errors.New("empty portrait")
	}
	if headCrop {
		cropped, cerr := portrait.CropHeadSquare(data, portrait.DefaultSize)
		if cerr != nil {
			slog.Warn("portrait head crop failed, storing the original", "person", personID, "err", cerr)
		} else {
			data = cropped
		}
	}
	w, h, _ := imageinfo.Dimensions(data)
	idStr := strconv.FormatInt(personID, 10)
	relDir := filepath.Join("images", "people", idStr)
	if err := os.MkdirAll(filepath.Join(s.DataDir, relDir), 0o755); err != nil {
		return false, err
	}
	relPath := filepath.ToSlash(filepath.Join(relDir, fmt.Sprintf("avatar-%d.jpg", time.Now().UnixNano())))
	if err := os.WriteFile(filepath.Join(s.DataDir, filepath.FromSlash(relPath)), data, 0o644); err != nil {
		return false, err
	}
	res, err := s.Q.InsertPersonAvatar(ctx, model.InsertPersonAvatarParams{
		PersonID:  sql.NullInt64{Int64: personID, Valid: true},
		Path:      relPath,
		Width:     sql.NullInt64{Int64: int64(w), Valid: w > 0},
		Height:    sql.NullInt64{Int64: int64(h), Valid: h > 0},
		SourceUrl: nsStr(url),
		Source:    nsStr(owner),
		CreatedAt: s.nowStr(),
	})
	if err != nil {
		_ = os.Remove(filepath.Join(s.DataDir, filepath.FromSlash(relPath)))
		return false, err
	}
	imgID, _ := res.LastInsertId()
	if err := s.Q.SetPersonImageOverride(ctx, model.SetPersonImageOverrideParams{
		ImageID:         sql.NullInt64{Int64: imgID, Valid: true},
		ImageOverrideID: sql.NullInt64{Int64: imgID, Valid: true},
		UpdatedAt:       s.nowStr(),
		ID:              personID,
	}); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) personAliases(ctx context.Context, personID int64) []string {
	rows, err := s.Q.ListAllPersonAliases(ctx)
	if err != nil {
		return nil
	}
	var out []string
	for _, a := range rows {
		if a.PersonID == personID {
			out = append(out, a.Alias)
		}
	}
	return out
}

// persistPersonProfile writes the non-user-owned profile fields of one draft
// and adds any new aliases. Fields owned by the user (field_owners=user) are
// left untouched; a missing draft value never wipes the stored one.
func (s *Service) persistPersonProfile(ctx context.Context, p model.Person, d *PersonDraft, owner string) ([]string, error) {
	owners := map[string]string{}
	if p.FieldOwners != "" {
		_ = json.Unmarshal([]byte(p.FieldOwners), &owners)
	}
	var fields []string
	str := func(name string, cur sql.NullString, in string) sql.NullString {
		if in == "" || owners[name] == "user" {
			return cur
		}
		if cur.String != in || !cur.Valid {
			fields = append(fields, name)
		}
		owners[name] = owner
		return sql.NullString{String: in, Valid: true}
	}
	num := func(name string, cur sql.NullInt64, in int64) sql.NullInt64 {
		if in <= 0 || owners[name] == "user" {
			return cur
		}
		if cur.Int64 != in || !cur.Valid {
			fields = append(fields, name)
		}
		owners[name] = owner
		return sql.NullInt64{Int64: in, Valid: true}
	}
	params := model.UpdatePersonProfileParams{
		ID:         p.ID,
		Kana:       str("kana", p.Kana, d.Kana),
		Romaji:     str("romaji", p.Romaji, d.Romaji),
		Gender:     p.Gender,
		Birthday:   str("birthday", p.Birthday, d.BirthDate),
		HeightCm:   num("height_cm", p.HeightCm, d.HeightCm),
		BustCm:     num("bust_cm", p.BustCm, d.BustCm),
		WaistCm:    num("waist_cm", p.WaistCm, d.WaistCm),
		HipsCm:     num("hips_cm", p.HipsCm, d.HipCm),
		Cup:        str("cup", p.Cup, d.Cup),
		Birthplace: str("birthplace", p.Birthplace, d.Birthplace),
		BloodType:  str("blood_type", p.BloodType, d.BloodType),
		DebutYear:  num("debut_year", p.DebutYear, d.DebutYear),
		UpdatedAt:  s.nowStr(),
	}
	if err := s.Q.UpdatePersonProfile(ctx, params); err != nil {
		return nil, err
	}
	if len(fields) > 0 {
		b, _ := json.Marshal(owners)
		if err := s.Q.SetPersonOwners(ctx, model.SetPersonOwnersParams{
			FieldOwners: string(b), UpdatedAt: s.nowStr(), ID: p.ID,
		}); err != nil {
			return nil, err
		}
	}
	for _, alias := range d.Aliases {
		na := normalizeName(alias)
		if na == "" || na == p.NormalizedName {
			continue
		}
		if err := s.Q.InsertPersonAlias(ctx, model.InsertPersonAliasParams{
			PersonID: p.ID, Alias: strings.TrimSpace(alias), NormalizedAlias: na, Source: owner,
		}); err != nil {
			return nil, err
		}
	}
	sort.Strings(fields)
	return fields, nil
}
