package scrape

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"strings"

	"github.com/neodeng23/Vela/core/model"
)

// WorkLink is one link-capable source for a work: the URL the user opens in a
// browser to look the work up on the source's own site, then pastes the found
// work-page URL back into the scrape dialog.
type WorkLink struct {
	Source string `json:"source"`
	URL    string `json:"url"`
}

// WorkLinks lists the sources routed for the work's kind that accept a pasted
// work-page URL (see sourceForURL), each with its own-site URL for the work.
// Sources without a URL spelling (or a work without any routable kind) yield
// an empty list, not an error.
func (s *Service) WorkLinks(ctx context.Context, workID int64) ([]WorkLink, error) {
	w, err := s.Q.GetWork(ctx, workID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	kind := classify(w)
	out := []WorkLink{}
	if kind == "" {
		return out, nil
	}
	for _, name := range s.Route(kind) {
		if _, ok := sourceForURL(siteBaseURL(name)); !ok {
			continue
		}
		out = append(out, WorkLink{Source: name, URL: siteWorkURL(name, w)})
	}
	return out, nil
}

// siteBaseURL is the source's site origin (used to test URL-scrape support
// through sourceForURL without a separate table).
func siteBaseURL(source string) string {
	switch source {
	case "javdb":
		return "https://javdb.com/"
	case "javbus":
		return "https://www.javbus.com/"
	case "dmm":
		return "https://video.dmm.co.jp/"
	case "r18dev":
		return "https://r18.dev/"
	case "1pondo":
		return "https://www.1pondo.tv/"
	case "caribbeancom":
		return "https://www.caribbeancom.com/"
	case "fc2cmadb":
		return "https://fc2cmadb.com/"
	case "tmdb":
		return "https://www.themoviedb.org/"
	}
	return ""
}

// siteWorkURL builds the source's own page for the work: the work page when
// the number (or TMDB id) is known, otherwise the site root so the user can
// still search on the site directly.
func siteWorkURL(source string, w model.Work) string {
	code := strings.TrimSpace(w.JavNumber.String)
	title := strings.TrimSpace(w.Title)
	switch source {
	case "javdb":
		q := code
		if q == "" {
			q = title
		}
		if q != "" {
			return "https://javdb.com/search?" + url.Values{"q": {q}, "f": {"all"}}.Encode()
		}
	case "javbus":
		if code != "" {
			return "https://www.javbus.com/" + url.PathEscape(code)
		}
	case "dmm":
		if cid := guessedCID(code); cid != "" {
			return "https://video.dmm.co.jp/av/content/?id=" + cid
		}
	case "r18dev":
		if code != "" {
			return "https://r18.dev/videos/vod/movies/detail/-/dvd_id=" + url.PathEscape(code) + "/"
		}
	case "1pondo":
		if onePondoCodeRe.MatchString(code) {
			return "https://www.1pondo.tv/movies/" + code + "/"
		}
	case "caribbeancom":
		if caribCodeRe.MatchString(code) {
			return "https://www.caribbeancom.com/moviepages/" + code + "/"
		}
	case "fc2cmadb":
		id := fc2VideoID(code)
		if id == "" {
			id = fc2VideoID(title)
		}
		if id != "" {
			return "https://fc2cmadb.com/articles/" + id
		}
	case "tmdb":
		if tmdb := strings.TrimSpace(w.TmdbID.String); tmdb != "" {
			if typ, id, ok := strings.Cut(tmdb, ":"); ok && (typ == "movie" || typ == "tv") && id != "" {
				return "https://www.themoviedb.org/" + typ + "/" + id
			}
		}
		if title != "" {
			return "https://www.themoviedb.org/search?" + url.Values{"query": {title}}.Encode()
		}
	}
	return siteBaseURL(source)
}
