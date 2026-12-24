package naming

import (
	"regexp"
	"strings"
)

// ParseJAV parses a file stem from a jav / jav_fc2 library.
func ParseJAV(libraryKind, stem string) Parsed {
	num := ParseNumberFromText(stem)
	if num == "" {
		return Parsed{Error: ErrNoNumber, Edition: detectEdition(stem), QualityTag: qualityTag(stem)}
	}
	family := ""
	switch {
	case libraryKind == LibraryJAVFC2 || strings.HasPrefix(num, "FC2-"):
		family = "fc2"
	case isAmateurCode(num, stem):
		family = "amateur"
	case isUncensoredCode(num):
		family = "uncensored"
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

var (
	// Date-style codes (MMDDYY_nnn / MMDDYY-nnn): 一本道 family uses "_",
	// Caribbeancom uses "-"; the six digits must be a valid month/day.
	uncensoredDateCode = regexp.MustCompile(`^(?:0[1-9]|1[0-2])(?:0[1-9]|[12][0-9]|3[01])[0-9]{2}[-_][0-9]{2,4}$`)
	// Censored-shaped codes from studios that only release uncensored titles
	// (S Model, Sky High, Catwalk, Dragon, LAF).
	uncensoredLabelled = regexp.MustCompile(`(?i)^(?:SMBD|SMD|SMDV|S2M|S2MBD|SKY|SKYHD|CWP|CWPBD|DRG|DRGBD|LAF|LAFBD)-[0-9]{2,5}$`)
	uncensoredHeyzo    = regexp.MustCompile(`(?i)^HEYZO-[0-9]{2,5}$`)
	uncensoredTokyoHot = regexp.MustCompile(`(?i)^(?:[NK][0-9]{3,5}|RED[0-9]{2,4}|SKY[0-9]{3,5}|EX[0-9]{4})$`)
	uncensoredKirari   = regexp.MustCompile(`(?i)^MKB?D-S[0-9]{2,4}$`)
)

// isUncensoredCode matches the uncensored-number shapes (Peach catalog
// rules): date codes, HEYZO, Tokyo-Hot n/k/red, KIRARI and the uncensored
// studio label codes.
func isUncensoredCode(num string) bool {
	return uncensoredDateCode.MatchString(num) ||
		uncensoredLabelled.MatchString(num) ||
		uncensoredHeyzo.MatchString(num) ||
		uncensoredTokyoHot.MatchString(num) ||
		uncensoredKirari.MatchString(num)
}

// isAmateurCode marks the MGS amateur numbers: SIRO/STP/STN, or a three-digit
// MGS prefix in the file name (259LUXU-1475, 300MIUM-1225) that
// ParseNumberFromText drops from the stored number.
func isAmateurCode(num, stem string) bool {
	if i := strings.Index(num, "-"); i > 0 {
		switch strings.ToUpper(num[:i]) {
		case "SIRO", "STP", "STN":
			return true
		}
	}
	upStem := strings.ToUpper(stem)
	upNum := strings.ToUpper(num)
	for from := 0; from < len(upStem); {
		i := strings.Index(upStem[from:], upNum)
		if i < 0 {
			break
		}
		pos := from + i
		if pos >= 3 {
			pre := upStem[pos-3 : pos]
			if isDigitsOnly(pre) && (pos == 3 || !isAlnumByte(upStem[pos-4])) {
				return true
			}
		}
		from = pos + 1
	}
	return false
}

func isDigitsOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

func isAlnumByte(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
