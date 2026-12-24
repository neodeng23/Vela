package naming

import "strings"

// ParseJAV parses a file stem from a jav / jav_fc2 library.
func ParseJAV(libraryKind, stem string) Parsed {
	num := ParseNumberFromText(stem)
	if num == "" {
		return Parsed{Error: ErrNoNumber, Edition: detectEdition(stem), QualityTag: qualityTag(stem)}
	}
	family := ""
	if libraryKind == LibraryJAVFC2 || strings.HasPrefix(num, "FC2-") {
		family = "fc2"
	}
	return Parsed{
		Kind:       KindJAV,
		Number:     num,
		Family:     family,
		Edition:    detectEdition(stem),
		DiscIndex:  parseDisc(stem, num),
		QualityTag: qualityTag(stem),
	}
}
