package naming

import (
	"regexp"
	"strings"
)

var (
	epSRe    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s(\d{1,2})[._\- ]?e(?:p)?(\d{1,3})(?:[-~]?(?:e|ep)?(\d{1,3}))?(?:$|[^0-9])`)
	epXRe    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(\d{1,2})x(\d{1,3})(?:[-~]?x?(\d{1,3}))?(?:$|[^0-9])`)
	epERe    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:episode|ep|e)[._\- ]?(\d{1,3})(?:[-~]?(?:episode|ep|e)?(\d{1,3}))?(?:$|[^0-9])`)
	epCJKRe  = regexp.MustCompile(`第\s*(\d{1,3})\s*[集话話]`)
	epBareRe = regexp.MustCompile(`(?:^|[ ._\-])0*(\d{1,3})(?:[ ._\-]+(?:1080p|2160p|720p|4k|fhd|hd|web|web-?dl|hdtv|bluray|bdrip|chs|cht|x264|x265|hevc|aac))?$`)

	seasonDirRe = regexp.MustCompile(`(?i)^(?:season[ ._\-]*|s)(\d{1,2})$`)
	seasonCNRe  = regexp.MustCompile(`第\s*([0-9一二三四五六七八九十]+)\s*季`)
	specialRe   = regexp.MustCompile(`(?i)^(?:specials?|特别篇|特別篇)$`)
	seasonHint  = regexp.MustCompile(`(?i)第\s*[0-9一二三四五六七八九十]+\s*季|season[ ._\-]*\d{1,2}|[. _\-]s\d{1,2}(?:[. _\-]|$)`)
)

type episodeMatch struct {
	season    int // -1 = not stated in the name
	episode   int
	end       int
	prefixEnd int // index where the name prefix (title) ends
}

func optInt(s string) int {
	if s == "" {
		return 0
	}
	return atoi(s)
}

func matchEpisode(stem string) (episodeMatch, bool) {
	if m := epSRe.FindStringSubmatchIndex(stem); m != nil {
		return episodeMatch{
			season:    atoi(stem[m[2]:m[3]]),
			episode:   atoi(stem[m[4]:m[5]]),
			end:       optInt(subGroup(stem, m, 3)),
			prefixEnd: m[2],
		}, true
	}
	if m := epXRe.FindStringSubmatchIndex(stem); m != nil {
		return episodeMatch{
			season:    atoi(stem[m[2]:m[3]]),
			episode:   atoi(stem[m[4]:m[5]]),
			end:       optInt(subGroup(stem, m, 3)),
			prefixEnd: m[2],
		}, true
	}
	if m := epERe.FindStringSubmatchIndex(stem); m != nil {
		return episodeMatch{
			season:    -1,
			episode:   atoi(stem[m[2]:m[3]]),
			end:       optInt(subGroup(stem, m, 2)),
			prefixEnd: m[2],
		}, true
	}
	if m := epCJKRe.FindStringSubmatchIndex(stem); m != nil {
		return episodeMatch{season: -1, episode: atoi(stem[m[2]:m[3]]), prefixEnd: m[0]}, true
	}
	if m := epBareRe.FindStringSubmatchIndex(stem); m != nil {
		ep := atoi(stem[m[2]:m[3]])
		// A bare number left of nothing but separators looks like an episode
		// number ("剧名 01"); 4-digit years never match the {1,3} quantifier.
		if ep >= 1 {
			return episodeMatch{season: -1, episode: ep, prefixEnd: m[0]}, true
		}
	}
	return episodeMatch{}, false
}

func subGroup(s string, m []int, group int) string {
	if len(m) <= group*2+1 || m[group*2] < 0 {
		return ""
	}
	return s[m[group*2]:m[group*2+1]]
}

// ParseEpisode parses an episode file. It returns a zero Parsed (Kind == "")
// when the name carries no episode marker.
func ParseEpisode(dirs []string, stem string) Parsed {
	mi, ok := matchEpisode(stem)
	if !ok {
		return Parsed{}
	}
	season := mi.season
	if season < 0 {
		if sn, found := seasonFromDirs(dirs); found {
			season = sn
		} else {
			season = 1
		}
	}
	title, year := seriesFromContext(dirs, stem, mi)
	if title == "" {
		return Parsed{Error: ErrParse, QualityTag: qualityTag(stem)}
	}
	return Parsed{
		Kind:        KindEpisode,
		Season:      season,
		Episode:     mi.episode,
		EpisodeEnd:  mi.end,
		SeriesTitle: title,
		Year:        year,
		QualityTag:  qualityTag(stem),
	}
}

func seasonFromDirs(dirs []string) (int, bool) {
	for i := len(dirs) - 1; i >= 0; i-- {
		d := strings.TrimSpace(dirs[i])
		if m := seasonDirRe.FindStringSubmatch(d); m != nil {
			return atoi(m[1]), true
		}
		if m := seasonCNRe.FindStringSubmatch(d); m != nil {
			return cnNumber(m[1]), true
		}
		if specialRe.MatchString(d) {
			return 0, true
		}
	}
	return 0, false
}

func isSeasonDir(d string) bool {
	return seasonDirRe.MatchString(d) || specialRe.MatchString(d) || seasonCNRe.MatchString(d)
}

// seriesFromContext derives the series title and year: from the folder above
// the file (skipping season folders and the library's category folder), else
// from the file name prefix before the episode marker.
func seriesFromContext(dirs []string, stem string, mi episodeMatch) (string, int) {
	stemYear, _, _ := FindYear(stem)
	for i := len(dirs) - 1; i >= 1; i-- {
		d := dirs[i]
		if isSeasonDir(d) {
			continue
		}
		title, y := cleanSeriesDir(d)
		if title != "" {
			if y == 0 {
				y = stemYear
			}
			return title, y
		}
	}
	prefix := ""
	if mi.prefixEnd > 0 && mi.prefixEnd <= len(stem) {
		prefix = stem[:mi.prefixEnd]
	}
	if t, y := cleanSeriesDir(prefix); t != "" {
		return t, y
	}
	// Last resort: the stem with everything from the marker on removed.
	prefix = stem[:mi.prefixEnd]
	if t := cleanTitleText(cutReleaseTokens(cleanNoise(prefix))); t != "" {
		return t, stemYear
	}
	return "", 0
}

// cleanSeriesDir cleans a folder name into a series title + year.
func cleanSeriesDir(d string) (string, int) {
	s := cleanNoise(d)
	if s == "" {
		return "", 0
	}
	year, ys, ye := FindYear(s)
	if ys > 0 {
		s = s[:ys] + " " + s[ye:]
	}
	if loc := seasonHint.FindStringIndex(s); loc != nil {
		s = s[:loc[0]]
	}
	s = cutReleaseTokens(s)
	s = cleanTitleText(s)
	return s, year
}

// cleanTitleText normalises dots/underscores to spaces and trims punctuation.
func cleanTitleText(s string) string {
	s = strings.NewReplacer(".", " ", "_", " ").Replace(s)
	s = multiSpace.ReplaceAllString(s, " ")
	return strings.Trim(s, " -–—_.:：,，")
}

// cutReleaseTokens removes everything from the first release/quality token on.
func cutReleaseTokens(s string) string {
	if loc := releaseTokenRe.FindStringIndex(s); loc != nil {
		if loc[0] == 0 {
			return ""
		}
		s = s[:loc[0]]
	}
	return s
}

var cnDigits = map[rune]int{'一': 1, '二': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}

// cnNumber parses Chinese season numbers 1-99 (第二季, 第十二季) or digits.
func cnNumber(s string) int {
	if s == "" {
		return 0
	}
	if s[0] >= '0' && s[0] <= '9' {
		n := 0
		for _, c := range s {
			if c < '0' || c > '9' {
				break
			}
			n = n*10 + int(c-'0')
		}
		return n
	}
	total, afterTen := 0, false
	for _, r := range s {
		if r == '十' {
			if total == 0 {
				total = 1
			}
			total *= 10
			afterTen = true
			continue
		}
		v := cnDigits[r]
		if v == 0 {
			continue
		}
		if !afterTen {
			total = total*10 + v
		} else {
			total += v
		}
	}
	return total
}
