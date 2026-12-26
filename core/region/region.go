// Package region defines the content region (发行体系) of a work — the same
// five-value model Peach uses (jp / kr / cn / west / other) — plus the Chinese
// labels. Region answers "which release system is this from", not where it was
// shot and not the performer's nationality.
package region

import "github.com/neodeng23/Vela/core/personcat"

const (
	Unknown = ""
	Japan   = "jp"
	Korea   = "kr"
	China   = "cn"
	West    = "west"
	Other   = "other"
)

// Ordered is the stable display order.
func Ordered() []string {
	return []string{Japan, Korea, China, West, Other}
}

// Valid reports whether v is a storable region (empty string = 未判定).
func Valid(v string) bool {
	switch v {
	case Unknown, Japan, Korea, China, West, Other:
		return true
	}
	return false
}

// Label returns the Chinese label; 未判定 returns "".
func Label(v string) string {
	switch v {
	case Japan:
		return "日本"
	case Korea:
		return "韩国"
	case China:
		return "国产"
	case West:
		return "欧美"
	case Other:
		return "其他"
	}
	return ""
}

// FromCountriesJSON maps a work's TMDB production_countries JSON to a region:
// domestic (CN/HK/TW/MO) → cn, western countries → west, anything else → other.
// Empty input stays 未判定.
func FromCountriesJSON(raw string) string {
	if len(personcat.ParseCountries(raw)) == 0 {
		return Unknown
	}
	switch personcat.FromProductionCountriesJSON(raw) {
	case personcat.Domestic:
		return China
	case personcat.Western:
		return West
	case personcat.Other:
		return Other
	}
	return Unknown
}
