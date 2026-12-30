package main

import "encoding/json"

// coverShapeForKind is the fallback when a work has no poster dimensions yet.
// JAV jackets are usually landscape DVD covers; films/series use portrait
// posters. Once an image is stored its real aspect ratio always wins.
func coverShapeForKind(kind string) string {
	if kind == "jav" || kind == "image" {
		return "landscape"
	}
	return "portrait"
}

// coverShapeForImage decides the card framing from the stored poster's real
// orientation (the same rule applies everywhere: cards, detail hero, etc.),
// falling back to the kind heuristic only when dimensions are unavailable.
func coverShapeForImage(width, height int64, kind string) string {
	if width > 0 && height > 0 {
		if width > height {
			return "landscape"
		}
		return "portrait"
	}
	return coverShapeForKind(kind)
}

// ratingSourceFromOwners reads which source last set critic_rating from the
// work's field_owners JSON ("user" | "scrape:tmdb" | "scrape:javdb" | ...).
func ratingSourceFromOwners(raw string) string {
	if raw == "" {
		return ""
	}
	var owners map[string]string
	if err := json.Unmarshal([]byte(raw), &owners); err != nil {
		return ""
	}
	return owners["critic_rating"]
}
