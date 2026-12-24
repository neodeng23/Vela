package naming

// ParseMovie parses a movie file stem: year token out, release tokens cut,
// remaining text is the title guess.
func ParseMovie(stem string) Parsed {
	s := cleanNoise(stem)
	year, ys, ye := FindYear(s)
	title := s
	if ys > 0 {
		title = s[:ys] + " " + s[ye:]
	}
	title = cutReleaseTokens(title)
	title = cleanTitleText(title)
	if title == "" {
		return Parsed{Error: ErrParse, QualityTag: qualityTag(stem)}
	}
	return Parsed{Kind: KindMovie, TitleGuess: title, Year: year, QualityTag: qualityTag(stem)}
}
