package naming

import "testing"

func TestParseJAVLibrary(t *testing.T) {
	cases := []struct {
		file    string
		number  string
		edition string
		disc    int
	}{
		{"BF-591.mp4", "BF-591", "regular", 0},
		{"489155.com@START-695-LTX.mp4", "START-695", "leaked", 0},
		{"ABP-557-U-Leaked-LTX.mp4", "ABP-557", "leaked", 0},
		{"av4ch.com@ssni-631.restored.mp4", "SSNI-631", "regular", 0},
		{"DASS-776-LTX.mp4", "DASS-776", "leaked", 0},
		{"010126_100-PACO.mp4", "010126_100", "regular", 0},
		{"011320-001-carib-1080p.mp4", "011320-001", "regular", 0},
		{"253KAKU-214.mp4", "KAKU-214", "regular", 0},
		{"SAVR-1184.mp4", "SAVR-1184", "regular", 0},
		{"dsvr-1306.mp4", "DSVR-1306", "regular", 0},
	}
	for _, tc := range cases {
		p := Parse(LibraryJAV, nil, tc.file)
		if p.Kind != KindJAV || p.Number != tc.number || p.Edition != tc.edition || p.DiscIndex != tc.disc {
			t.Errorf("Parse(%q) = %+v", tc.file, p)
		}
	}
}

func TestParseJAVFC2(t *testing.T) {
	p := Parse(LibraryJAVFC2, nil, "FC2-PPV-5006406-2.mp4")
	if p.Kind != KindJAV || p.Number != "FC2-5006406" || p.Family != "fc2" || p.DiscIndex != 2 {
		t.Fatalf("FC2 disc parse = %+v", p)
	}
	if p := Parse(LibraryJAVFC2, nil, "FC2PPV-4968537-2.mp4"); p.Number != "FC2-4968537" || p.DiscIndex != 2 || p.Family != "fc2" {
		t.Fatalf("FC2PPV parse = %+v", p)
	}
	if p := Parse(LibraryJAVFC2, nil, "FC2-PPV-4993170.mp4"); p.Number != "FC2-4993170" || p.DiscIndex != 0 {
		t.Fatalf("FC2 single parse = %+v", p)
	}
}

func TestParseJAVNoNumber(t *testing.T) {
	p := Parse(LibraryJAV, nil, "完全无番号的文件.mp4")
	if p.Kind != "" || p.Error != ErrNoNumber {
		t.Fatalf("unmatched JAV = %+v", p)
	}
}

func TestParseJAVWestern(t *testing.T) {
	p := Parse(LibraryJAVWestern, nil, "Some Western Title 1080p.mp4")
	if p.Kind != KindJAV || p.Family != "western" || p.TitleGuess != "Some Western Title" {
		t.Fatalf("western = %+v", p)
	}
}

func TestParseMixedEpisodes(t *testing.T) {
	cases := []struct {
		name        string
		dirs        []string
		file        string
		season      int
		ep, epEnd   int
		seriesTitle string
		year        int
	}{
		{
			name: "sxxexx", dirs: []string{"欧美剧集", "1899"},
			file:   "1899.S01E01.2022.NF.WEB-DL.2160p.HEVC.DDP-Xiaomi.mkv",
			season: 1, ep: 1, seriesTitle: "1899", year: 2022,
		},
		{
			name: "range", dirs: []string{"动漫", "赛博朋克：边缘行者"},
			file:   "Cyberpunk.Edgerunners.S01E01-E03.2022.1080p.mkv",
			season: 1, ep: 1, epEnd: 3, seriesTitle: "赛博朋克：边缘行者", year: 2022,
		},
		{
			name: "e-only-with-year-folder", dirs: []string{"国剧", "暗算.Plot.Against.2006"},
			file:   "暗算.Plot.Against.2006.E01.4K.WEB-DL.H265.AAC-HotWEB.mp4",
			season: 1, ep: 1, seriesTitle: "暗算 Plot Against", year: 2006,
		},
		{
			name: "bare-number", dirs: []string{"国剧"},
			file:   "人民的名义 01.mp4",
			season: 1, ep: 1, seriesTitle: "人民的名义", year: 0,
		},
		{
			name: "season-folder", dirs: []string{"欧美剧集", "暗黑", "Season 2"},
			file:   "E01.mkv",
			season: 2, ep: 1, seriesTitle: "暗黑", year: 0,
		},
		{
			name: "season-folder-chinese", dirs: []string{"欧美剧集", "暗黑", "第二季"},
			file:   "第03集.mkv",
			season: 2, ep: 3, seriesTitle: "暗黑", year: 0,
		},
		{
			name: "season-specials", dirs: []string{"动漫", "某剧", "Specials"},
			file:   "S00E01.mkv",
			season: 0, ep: 1, seriesTitle: "某剧", year: 0,
		},
		{
			name: "season-explicit-in-name", dirs: []string{"欧美剧集", "暗黑", "Season 2"},
			file:   "暗黑.S02E03.1080p.mkv",
			season: 2, ep: 3, seriesTitle: "暗黑", year: 0,
		},
		{
			name: "top-level-series-with-season", dirs: []string{"绝命毒师", "S1"},
			file:   "E01.mkv",
			season: 1, ep: 1, seriesTitle: "绝命毒师", year: 0,
		},
		{
			name: "top-level-series-no-season", dirs: []string{"绝命毒师"},
			file:   "E02.mkv",
			season: 1, ep: 2, seriesTitle: "绝命毒师", year: 0,
		},
		{
			name: "year-in-series-folder", dirs: []string{"国剧", "庆余年 (2019)"},
			file:   "E01.mkv",
			season: 1, ep: 1, seriesTitle: "庆余年", year: 2019,
		},
		{
			name: "title-in-name-under-category", dirs: []string{"纪录片"},
			file:   "地球脉动.S01E01.1080p.mkv",
			season: 1, ep: 1, seriesTitle: "地球脉动", year: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := Parse(LibraryMixed, tc.dirs, tc.file)
			if p.Kind != KindEpisode {
				t.Fatalf("kind = %q (%+v)", p.Kind, p)
			}
			if p.Season != tc.season || p.Episode != tc.ep || p.EpisodeEnd != tc.epEnd || p.SeriesTitle != tc.seriesTitle || p.Year != tc.year {
				t.Fatalf("parse = %+v", p)
			}
		})
	}
}

func TestParseMixedMovies(t *testing.T) {
	cases := []struct {
		name  string
		dirs  []string
		file  string
		title string
		year  int
	}{
		{"basic", []string{"国内电影"}, "九品芝麻官.mp4", "九品芝麻官", 0},
		{"no-year-number-title", []string{"动漫"}, "2001太空漫游.mkv", "2001太空漫游", 0},
		{"zh-en-year", []string{"欧美电影"}, "阿凡达：火与烬.Avatar.Fire.and.Ash.2025.REPACK.HD1080P.X264.AAC.English.CHS.XLYS.mp4", "阿凡达:火与烬 Avatar Fire and Ash", 2025},
		{"collection-folder", []string{"欧美电影", "经典系列"}, "黑客帝国 The.Matrix.1999.mkv", "黑客帝国 The Matrix", 1999},
		{"year-in-parens", []string{"国内电影"}, "让子弹飞 (2010) 1080p.mkv", "让子弹飞", 2010},
		{"year-in-brackets", []string{"欧美电影"}, "Inception 【2010】 1080p.mkv", "Inception", 2010},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := Parse(LibraryMixed, tc.dirs, tc.file)
			if p.Kind != KindMovie || p.TitleGuess != tc.title || p.Year != tc.year {
				t.Fatalf("parse = %+v", p)
			}
		})
	}
}

func TestParseMovieJunk(t *testing.T) {
	p := Parse(LibraryMovie, nil, "____.mp4")
	if p.Kind != "" || p.Error != ErrParse {
		t.Fatalf("junk movie = %+v", p)
	}
}

func TestSeasonCNNumber(t *testing.T) {
	cases := map[string]int{"一": 1, "二": 2, "十": 10, "十一": 11, "二十": 20, "二十一": 21, "12": 12}
	for s, want := range cases {
		if got := cnNumber(s); got != want {
			t.Errorf("cnNumber(%q) = %d, want %d", s, got, want)
		}
	}
}
