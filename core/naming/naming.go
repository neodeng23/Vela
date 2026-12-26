package naming

import (
	"path"
	"regexp"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// Library kinds — must match model.library.kind.
const (
	LibraryJAV        = "jav"
	LibraryJAVWestern = "jav_western"
	LibraryJAVFC2     = "jav_fc2"
	LibraryMovie      = "movie"
	LibrarySeries     = "series"
	LibraryMixed      = "mixed"
)

// Parsed is the naming result for one video file. Empty fields mean "not
// determined" (naming never guesses).
type Parsed struct {
	Kind        string // jav | movie | episode | "" (unparsable)
	Number      string // JAV number lookup key (e.g. ABP-557, FC2-123, 010126_100)
	Family      string // fc2 | amateur | uncensored | western | "" (family unknown until scrape)
	Edition     string // leaked | uncensored | regular | ""
	DiscIndex   int    // 0 = not a multi-disc part
	QualityTag  string // 4k | 1080p | 720p | ""
	Season      int    // episode only (0 = specials)
	Episode     int
	EpisodeEnd  int // one-file multi-episode: last episode number
	SeriesTitle string
	TitleGuess  string
	Year        int
	Error       string // no_number | parse_error
}

var (
	// mediaExtRe matches a trailing known media extension (with optional dirty
	// trailing dots/stars such as "mp4**.").
	mediaExtRe = regexp.MustCompile(`(?i)\.(mp4|m4v|mkv|avi|wmv|rmvb|rm|mov|mpg|mpeg|ts|m2ts|flv|webm|vob|iso|3gp|asf|m4a|mp3|wav|flac|srt|ass|ssa|vtt|sub|idx|sup|nfo)\*{0,2}\.?$`)
	sitePrefix = regexp.MustCompile(`(?i)^(?:[a-z0-9-]+\.)+[a-z]{2,10}@`)
	adBracket  = regexp.MustCompile(`\[[^\]]*\]`)
	adParen    = regexp.MustCompile(`(?i)\((?:[^)]*(?:www|\.com|\.net|\.vip|\.me|出品|首发|独家)[^)]*)\)`)
	yearToken  = regexp.MustCompile(`(?:^|[. _\-()（）\[\]【】])((?:19|20)\d{2})(?:$|[. _\-()（）\[\]【】])`)
	multiSpace = regexp.MustCompile(`\s+`)
)

// StripExtension removes a known trailing media extension from a file name.
func StripExtension(name string) string {
	return mediaExtRe.ReplaceAllString(name, "")
}

// BaseName returns the NFKC-normalised stem of a file name (no extension).
func BaseName(fileName string) string {
	return norm.NFKC.String(StripExtension(path.Base(fileName)))
}

// cleanNoise removes site prefixes and advertising segments from a stem.
func cleanNoise(stem string) string {
	s := sitePrefix.ReplaceAllString(stem, "")
	s = adBracket.ReplaceAllString(s, " ")
	s = adParen.ReplaceAllString(s, " ")
	return strings.TrimSpace(multiSpace.ReplaceAllString(s, " "))
}

// Parse names one video file.
//
// dirs are the directory components below the library root (e.g.
// ["欧美剧集","暗黑","Season 2"]); fileName is the base name with extension.
// libraryKind must be one of the Library* constants.
func Parse(libraryKind string, dirs []string, fileName string) Parsed {
	stem := BaseName(fileName)
	switch libraryKind {
	case LibraryJAV:
		return ParseJAV(LibraryJAV, stem)
	case LibraryJAVFC2:
		return ParseJAV(LibraryJAVFC2, stem)
	case LibraryJAVWestern:
		return ParseJAVWestern(stem)
	case LibraryMovie:
		return ParseMovie(stem)
	case LibrarySeries:
		p := ParseEpisode(dirs, stem)
		if p.Kind == "" && p.Error == "" {
			p = Parsed{Error: ErrParse, QualityTag: qualityTag(stem)}
		}
		return p
	default: // mixed
		return ParseMixed(dirs, stem)
	}
}

const (
	KindJAV     = "jav"
	KindMovie   = "movie"
	KindEpisode = "episode"
)

func ParseMixed(dirs []string, stem string) Parsed {
	// 影视/视频文件 is an unknown mixed drop box: treat as movies for now
	// (docs 07: 先按电影扫，看未匹配结果再说).
	forceMovie := len(dirs) > 0 && dirs[0] == "视频文件"
	if !forceMovie {
		if p := ParseEpisode(dirs, stem); p.Kind == KindEpisode {
			return p
		} else if p.Error != "" {
			// An episode-looking name that could not be completed (e.g. no
			// series title) stays in the unmatched pool rather than becoming
			// a wrong movie.
			return p
		}
	}
	return ParseMovie(stem)
}

// ParseJAVWestern handles the numberless western libraries (E/G/xz):
// title = cleaned file name, family western.
func ParseJAVWestern(stem string) Parsed {
	title := TitleFromStem(stem)
	if title == "" {
		return Parsed{Error: ErrParse}
	}
	return Parsed{Kind: KindJAV, TitleGuess: title, Family: "western", Edition: detectEdition(stem), DiscIndex: parseDisc(stem, "")}
}

const (
	ErrNoNumber = "no_number"
	ErrParse    = "parse_error"
)

// TitleFromStem turns a raw stem into a readable title: noise removed, release
// tokens cut, dots turned into spaces.
func TitleFromStem(stem string) string {
	s := cleanNoise(stem)
	// Cut at the first release/quality token.
	if loc := releaseTokenRe.FindStringIndex(s); loc != nil && loc[0] > 0 {
		s = s[:loc[0]]
	}
	s = strings.NewReplacer(".", " ", "_", " ").Replace(s)
	s = multiSpace.ReplaceAllString(s, " ")
	s = strings.Trim(s, " -–—_.")
	if s == "" {
		return ""
	}
	return s
}

// FindYear finds a standalone release year token in s (0 if none).
func FindYear(s string) (year int, start, end int) {
	m := yearToken.FindStringSubmatchIndex(s)
	if m == nil {
		return 0, -1, -1
	}
	// group 1 spans m[2]:m[3]
	y := 0
	for _, ch := range s[m[2]:m[3]] {
		y = y*10 + int(ch-'0')
	}
	if y < 1900 || y > 2040 {
		return 0, -1, -1
	}
	return y, m[2], m[3]
}

var emptyBracketRe = regexp.MustCompile(`[\(（\[【]\s*[\)）\]】]`)

// cutYear removes the year token s[start:end] and collapses the empty bracket
// pair it leaves behind ("剧名 (2019)" → "剧名", not "剧名 ( )").
func cutYear(s string, start, end int) string {
	if start < 0 || end < start || end > len(s) {
		return s
	}
	out := s[:start] + " " + s[end:]
	out = emptyBracketRe.ReplaceAllString(out, " ")
	return multiSpace.ReplaceAllString(out, " ")
}

var releaseTokenRe = regexp.MustCompile(`(?i)(?:^|[.\s_\-(\[])` +
	`(?:2160p|1440p|1080[pi]|720p|480p|576p|4k|uhd|fhd|hdrip|hd|hdr10?|dv|dolby|vision|` +
	`x264|x265|h\.?264|h\.?265|hevc|avc|xvid|divx|10bit|8bit|` +
	`aac(?:2\.0|5\.1)?|ac3|eac3|dts(?:-hd)?|truehd|flac|ddp?(?:5\.1|2\.0)?|opus|mp3|` +
	`bluray|blu-ray|bdrip|brrip|web-?dl|webrip|web|hdtv|dvdrip|dvdscr|remux|repack|proper|internal|limited|` +
	`chs|cht|chinese|english|eng|jpn|japanese|kor|korean|multi|subs?|amzn|nf|dsnp|hmax|atvp|hulu|` +
	`xlys|mp4|mkv|avi|rmvb)`)

// detectEdition decides the file edition from name tokens (edition is a file
// property, not a work property).
func detectEdition(stem string) string {
	lower := strings.ToLower(stem)
	switch {
	case strings.Contains(lower, "-ltx"), strings.Contains(lower, "leaked"):
		return "leaked"
	case strings.Contains(lower, "-uncensored"), strings.Contains(lower, "-uc"),
		strings.Contains(lower, "无码"), hasToken(lower, "-u"):
		return "uncensored"
	default:
		return "regular"
	}
}

func hasToken(lower, token string) bool {
	return strings.HasSuffix(lower, token) || strings.Contains(lower, token+".") ||
		strings.Contains(lower, token+" ") || strings.Contains(lower, token+"-")
}

// qualityTag extracts a coarse quality tag from the name.
func qualityTag(stem string) string {
	l := strings.ToLower(stem)
	switch {
	case strings.Contains(l, "2160p"), strings.Contains(l, "4k"), strings.Contains(l, "uhd"):
		return "4k"
	case strings.Contains(l, "1080p"), strings.Contains(l, "fhd"):
		return "1080p"
	case strings.Contains(l, "720p"):
		return "720p"
	}
	return ""
}

var (
	discWordRe  = regexp.MustCompile(`(?i)(?:^|[._\- ])(?:cd|disc|disk|dvd|part|pt|whole|high|hd|fhd)[._\- ]?0*(\d{1,2})$`)
	discNumRe   = regexp.MustCompile(`(?i)[._\- ]0*(\d{1,2})$`)
	discLetRe   = regexp.MustCompile(`(?i)[._\- ]([a-f])$`)
	discQuality = regexp.MustCompile(`(?i)[._\- ](?:uncensored|u|ch|chs|sub|10bit|8bit)$`)
)

// parseDisc extracts a trailing disc/part marker. bodyHint is the already
// parsed JAV number (empty for numberless libraries): for a bare-number
// marker the remainder must keep parsing to the same number so that the
// number itself is never mistaken for a disc index.
func parseDisc(stem, bodyHint string) int {
	s := stem
	for {
		ns := discQuality.ReplaceAllString(s, "")
		if ns == s {
			break
		}
		s = ns
	}
	try := func(rest string, disc int) int {
		if disc < 1 || disc > 20 {
			return 0
		}
		if bodyHint != "" {
			if ParseNumberFromText(rest) != bodyHint {
				return 0
			}
		} else if strings.TrimSpace(rest) == "" {
			return 0
		}
		return disc
	}
	if m := discWordRe.FindStringSubmatch(s); m != nil {
		idx := discWordRe.FindStringSubmatchIndex(s)
		return try(strings.TrimSpace(s[:idx[0]]), atoi(m[1]))
	}
	if m := discNumRe.FindStringSubmatch(s); m != nil {
		idx := discNumRe.FindStringSubmatchIndex(s)
		if d := try(strings.TrimSpace(s[:idx[0]]), atoi(m[1])); d != 0 {
			return d
		}
	}
	if m := discLetRe.FindStringSubmatch(s); m != nil {
		idx := discLetRe.FindStringSubmatchIndex(s)
		rest := strings.TrimSpace(s[:idx[0]])
		if bodyHint != "" && ParseNumberFromText(rest) == bodyHint {
			return int(m[1][0]-'a') + 1
		}
	}
	return 0
}

func atoi(s string) int {
	n := 0
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return 0
		}
		n = n*10 + int(ch-'0')
	}
	return n
}
