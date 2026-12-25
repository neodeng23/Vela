// Package personcat defines actor categories shared by scraping, backfill and
// the admin UI.
package personcat

import (
	"encoding/json"
	"strings"
)

const (
	Domestic      = "domestic"       // 国内演员
	Western       = "western"        // 欧美演员
	WesternAdult  = "western_adult"  // 欧美成人演员
	JapaneseAdult = "japanese_adult" // 日本成人演员
	Other         = "other"          // 其他演员
)

// Ordered returns the stable category order for listings/tabs.
func Ordered() []string {
	return []string{Domestic, Western, WesternAdult, JapaneseAdult, Other}
}

// Valid reports whether v is a supported category id.
func Valid(v string) bool {
	switch v {
	case Domestic, Western, WesternAdult, JapaneseAdult, Other:
		return true
	}
	return false
}

// Label returns the Chinese display label.
func Label(v string) string {
	switch v {
	case Domestic:
		return "国内演员"
	case Western:
		return "欧美演员"
	case WesternAdult:
		return "欧美成人演员"
	case JapaneseAdult:
		return "日本成人演员"
	case Other:
		return "其他演员"
	}
	return "未分类"
}

// ForScrapeKind maps a scrape routing kind to an adult category.
func ForScrapeKind(kind string) string {
	if kind == "jav_western" {
		return WesternAdult
	}
	return JapaneseAdult
}

// IsAdultScrapeKind reports whether kind is any JAV routing kind.
func IsAdultScrapeKind(kind string) bool {
	switch kind {
	case "jav_censored", "jav_amateur", "jav_uncensored", "fc2", "jav_western":
		return true
	}
	return false
}

var domesticCountries = map[string]bool{"CN": true, "HK": true, "TW": true, "MO": true}

var westernCountries = map[string]bool{
	"US": true, "GB": true, "UK": true, "CA": true, "AU": true, "NZ": true, "IE": true,
	"FR": true, "DE": true, "IT": true, "ES": true, "PT": true, "NL": true, "BE": true,
	"LU": true, "CH": true, "AT": true, "SE": true, "NO": true, "DK": true, "FI": true,
	"IS": true, "PL": true, "CZ": true, "SK": true, "HU": true, "RO": true, "BG": true,
	"GR": true, "HR": true, "SI": true, "RS": true, "BA": true, "AL": true, "EE": true,
	"LV": true, "LT": true, "UA": true, "BY": true, "RU": true, "IL": true, "TR": true,
	"MX": true, "BR": true, "AR": true, "CL": true, "CO": true, "PE": true, "UY": true,
	"VE": true, "ZA": true,
}

// FromCountries classifies a work/country list into domestic, western or other.
func FromCountries(countries []string) string {
	hasDomestic := false
	hasWestern := false
	for _, c := range countries {
		c = strings.ToUpper(strings.TrimSpace(c))
		if domesticCountries[c] {
			hasDomestic = true
		}
		if westernCountries[c] {
			hasWestern = true
		}
	}
	if hasDomestic {
		return Domestic
	}
	if hasWestern {
		return Western
	}
	return Other
}

// ParseCountries reads the JSON array of ISO country codes stored on work.
func ParseCountries(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err == nil {
		return out
	}
	// Some historical rows may hold an array of TMDB objects {iso_3166_1}.
	var objs []struct {
		Code string `json:"iso_3166_1"`
	}
	if err := json.Unmarshal([]byte(raw), &objs); err == nil {
		for _, o := range objs {
			if o.Code != "" {
				out = append(out, o.Code)
			}
		}
	}
	return out
}

// FromProductionCountriesJSON classifies countries stored on work.
func FromProductionCountriesJSON(raw string) string {
	return FromCountries(ParseCountries(raw))
}
