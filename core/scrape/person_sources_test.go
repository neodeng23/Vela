package scrape

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeng23/Vela/core/model"
)

// minnano-av profile fixtures (same shapes as Peach's
// test_performer_profile_followup MINNANO_PROFILE / MINNANO_SPARSE).
const minnanoProfileHTML = `<!doctype html><html lang="ja"><head>
<link rel="canonical" href="https://www.minnano-av.com/actress387589.html">
</head><body>
<h1>美ノ嶋めぐり<span>みのしまめぐり / Minoshima Meguri</span></h1>
<div class="act-profile">
	<table width="100%" cellspacing="0" cellpadding="0" border="0">
		<tr><td><span>別名</span><p>中村めぐり （なかむらめぐり / Nakamura Meguri）</p></td></tr>
		<tr><td><span>生年月日</span><p>2001年12月08日
			（現在 <a href="actress_list.php?birthday=2001-12-08">24歳</a>）いて座</p></td></tr>
		<tr><td><span>サイズ</span><p>T156 / B86(<a href="actress_list.php?cup=E">Eカップ</a>) / W58 / H85 / S</p></td></tr>
		<tr><td><span>血液型</span><p><a href="actress_list.php?blood_type=B">B型</a></p></td></tr>
		<tr><td><span>出身地</span><p><a href="actress_list.php?place=29">奈良県</a></p></td></tr>
		<tr><td><span>所属事務所</span><p><a href="actress_list.php?production=831">LINX</a></p></td></tr>
		<tr><td><span>AV出演期間</span><p>2021年 -</p></td></tr>
		<tr><td><span>デビュー作品</span><p>新人 プレステージ専属デビュー（2021年05月 21日）</p></td></tr>
	</table></div>
<div class="comment"><table><tr><td><span>生年月日</span><p>1990年01月01日</p></td></tr></table></div>
</body></html>`

const minnanoSparseHTML = `<!doctype html><html lang="ja"><head>
<link rel="canonical" href="https://www.minnano-av.com/actress12345.html">
</head><body>
<h1>白石まり<span>しらいしまり / </span></h1>
<div class="act-profile"><table>
<tr><td><span>サイズ</span><p>T- / B-(-カップ) / W- / H-</p></td></tr>
<tr><td><span>AV出演期間</span><p>2015年 - 2019年</p></td></tr>
<tr><td><span>デビュー作品</span><p>はじめての撮影</p></td></tr>
</table></div></body></html>`

const avbaseTalentHTML = `<!doctype html><html><head>
<script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"talent":{"id":4830,"meta":{"basic_info":{"birthday":"1993-08-16","height":"159","bust":"90","waist":"57","hip":"88","cup":"H","blood_type":"A","prefectures":"愛知県名古屋市中区","hobby":"犬の散歩"}},"actors":[{"name":"三上悠亜"},{"name":"三上悠亜（旧）"}],"primary":{"name":"三上悠亜","ruby":"みかみゆあ"}},"talents":[{"id":4830}]}}}</script>
</head><body></body></html>`

func TestParseMinnanoProfile(t *testing.T) {
	p, ok := parseMinnanoProfile(minnanoProfileHTML)
	if !ok {
		t.Fatal("profile not parsed")
	}
	if p.Name != "美ノ嶋めぐり" || p.Kana != "みのしまめぐり" || p.Romaji != "Minoshima Meguri" {
		t.Fatalf("name/reading = %+v", p)
	}
	if p.BirthDate != "2001-12-08" || p.HeightCm != 156 || p.BustCm != 86 || p.WaistCm != 58 ||
		p.HipCm != 85 || p.Cup != "E" || p.BloodType != "B" || p.Birthplace != "奈良県" || p.DebutYear != 2021 {
		t.Fatalf("profile = %+v", p)
	}
	if len(p.Aliases) != 1 || p.Aliases[0] != "中村めぐり" {
		t.Fatalf("aliases = %+v", p.Aliases)
	}

	sp, ok := parseMinnanoProfile(minnanoSparseHTML)
	if !ok {
		t.Fatal("sparse profile not parsed")
	}
	if sp.BirthDate != "" || sp.HeightCm != 0 || sp.Cup != "" || sp.Kana != "しらいしまり" || sp.Romaji != "" {
		t.Fatalf("sparse = %+v", sp)
	}
	if sp.DebutYear != 2015 {
		t.Fatalf("sparse debut year = %d", sp.DebutYear)
	}
	if _, ok := parseMinnanoProfile("<html><body>no profile</body></html>"); ok {
		t.Fatal("non-profile page parsed as profile")
	}
}

func TestMinnanoFetchPerson(t *testing.T) {
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.Path)
		switch {
		case strings.HasPrefix(r.URL.Path, "/search_result.php"):
			word := r.URL.Query().Get("search_word")
			if word == "美ノ嶋めぐり" {
				http.Redirect(w, r, "/actress387589.html", http.StatusFound)
				return
			}
			// no unique hit: stay on the search page with a list
			io.WriteString(w, `<html><body><a href="actress1.html">someone else</a></body></html>`)
		case r.URL.Path == "/actress387589.html":
			io.WriteString(w, minnanoProfileHTML)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	m := NewMinnano(t.TempDir())
	m.Base = srv.URL
	m.HTTP = srv.Client()
	m.slot = nil
	d, err := m.FetchPerson(context.Background(), PersonQuery{Name: "美ノ嶋めぐり", Aliases: []string{"中村めぐり"}})
	if err != nil {
		t.Fatal(err)
	}
	if d.Source != "minnano-av" || d.BirthDate != "2001-12-08" || d.HeightCm != 156 || d.BustCm != 86 ||
		d.WaistCm != 58 || d.HipCm != 85 || d.Cup != "E" || d.BloodType != "B" || d.Birthplace != "奈良県" ||
		d.DebutYear != 2021 || d.Kana != "みのしまめぐり" || d.Romaji != "Minoshima Meguri" {
		t.Fatalf("draft = %+v", d)
	}
	if len(d.Aliases) != 1 || d.Aliases[0] != "中村めぐり" {
		t.Fatalf("aliases = %+v", d.Aliases)
	}

	if _, err := m.FetchPerson(context.Background(), PersonQuery{Name: "不存在的人"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown name err = %v (want ErrNotFound)", err)
	}
	if len(hits) == 0 {
		t.Fatal("no request reached the fake minnano server")
	}
}

func TestParseAvbaseTalent(t *testing.T) {
	parsed, ok := parseAvbaseTalent(avbaseTalentHTML)
	if !ok {
		t.Fatal("avbase talent not parsed")
	}
	if parsed.Talents != 1 || parsed.ID != "4830" || len(parsed.Names) != 2 || parsed.Names[0] != "三上悠亜" {
		t.Fatalf("parsed = %+v", parsed)
	}
	d := parsed.Talent
	if d.BirthDate != "1993-08-16" || d.HeightCm != 159 || d.BustCm != 90 || d.WaistCm != 57 || d.HipCm != 88 ||
		d.Cup != "H" || d.BloodType != "A" || d.Birthplace != "愛知県名古屋市中区" || d.Kana != "みかみゆあ" {
		t.Fatalf("draft = %+v", d)
	}
	if _, ok := parseAvbaseTalent("<html><body>Just a moment</body></html>"); ok {
		t.Fatal("challenge page parsed as talent")
	}
}

func TestAvbaseFetchPerson(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/talents/") {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/talents/三上悠亜" {
			io.WriteString(w, avbaseTalentHTML)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	a := NewAvbase(t.TempDir())
	a.Base = srv.URL
	a.HTTP = srv.Client()
	a.slot = nil
	d, err := a.FetchPerson(context.Background(), PersonQuery{Name: "三上悠亜"})
	if err != nil {
		t.Fatal(err)
	}
	if d.Source != "avbase" || d.SourceID != "4830" || d.BirthDate != "1993-08-16" || d.Cup != "H" {
		t.Fatalf("draft = %+v", d)
	}
	if _, err := a.FetchPerson(context.Background(), PersonQuery{Name: "誰か"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown name err = %v", err)
	}
}

func TestScrapePersonFallbackOnlyFillsEmpty(t *testing.T) {
	dir := t.TempDir()
	db, q, err := model.Open(filepath.Join(dir, "vela.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	res, err := db.Exec(`INSERT INTO person (name, normalized_name, kind, category, birthday, bust_cm, created_at, updated_at)
		VALUES ('测试演员', '测试演员', 'jav_performer', 'japanese_adult', '1990-01-01', 65, '2026-12-26T00:00:00Z', '2026-12-26T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := res.LastInsertId()

	svc := NewService(q, db, dir)
	mn := &fakePersonSource{name: "minnano-av", policy: minnanoPolicy, search: func(ctx context.Context, pq PersonQuery) (*PersonDraft, error) {
		return nil, ErrNotFound
	}}
	av := &fakePersonSource{name: "avbase", policy: avbasePolicy, search: func(ctx context.Context, pq PersonQuery) (*PersonDraft, error) {
		return &PersonDraft{
			Source: "avbase", BirthDate: "1991-02-02", BustCm: 110, WaistCm: 59, Cup: "J",
		}, nil
	}}
	svc.SetPersonSource(mn)
	svc.SetPersonSource(av)

	out, err := svc.ScrapePerson(ctx, pid)
	if err != nil || out.Status != "ok" || out.Source != "avbase" {
		t.Fatalf("scrape = %+v %v", out, err)
	}
	p, _ := q.GetPersonRaw(ctx, pid)
	if p.Birthday.String != "1990-01-01" || p.BustCm.Int64 != 65 {
		t.Fatalf("fallback overwrote existing values: %+v", p)
	}
	if p.WaistCm.Int64 != 59 || p.Cup.String != "J" {
		t.Fatalf("fallback did not fill empty fields: %+v", p)
	}
	if len(out.Conflicts) != 2 {
		t.Fatalf("conflicts = %+v", out.Conflicts)
	}
	var owners map[string]string
	_ = json.Unmarshal([]byte(p.FieldOwners), &owners)
	if owners["waist_cm"] != "scrape:avbase" {
		t.Fatalf("owners = %+v", owners)
	}
	if _, ok := owners["bust_cm"]; ok {
		t.Fatalf("skipped field got an owner: %+v", owners)
	}

	// primary source (route index 0) may overwrite existing values
	mn.search = func(ctx context.Context, pq PersonQuery) (*PersonDraft, error) {
		return &PersonDraft{Source: "minnano-av", BirthDate: "1992-03-03"}, nil
	}
	out, err = svc.ScrapePerson(ctx, pid)
	if err != nil || out.Status != "ok" || out.Source != "minnano-av" {
		t.Fatalf("primary scrape = %+v %v", out, err)
	}
	p, _ = q.GetPersonRaw(ctx, pid)
	if p.Birthday.String != "1992-03-03" {
		t.Fatalf("primary did not overwrite birthday: %q", p.Birthday.String)
	}
}
