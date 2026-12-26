package naming

import (
	"strings"
	"unicode"

	"github.com/mozillazg/go-pinyin"
)

// CompareFolderNames orders folder names the way the browse/move pickers show
// them: Latin words A–Z (case-insensitive), then CJK names by their pinyin
// reading, then everything else (kana, hangul, symbols) by code point.
// Numbers sort before letters so "2024" stays near the top.
func CompareFolderNames(a, b string) int {
	ka, kb := folderSortKey(a), folderSortKey(b)
	if ka.rank != kb.rank {
		return ka.rank - kb.rank
	}
	if ka.text != kb.text {
		if ka.text < kb.text {
			return -1
		}
		return 1
	}
	// Same key (e.g. homophones): keep a stable, deterministic order.
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

type folderKey struct {
	rank int // 0 digits, 1 latin, 2 CJK (pinyin), 3 other
	text string
}

func folderSortKey(name string) folderKey {
	s := strings.TrimSpace(name)
	if s == "" {
		return folderKey{rank: 4}
	}
	r := []rune(s)[0]
	switch {
	case unicode.IsDigit(r):
		return folderKey{rank: 0, text: strings.ToLower(s)}
	case r < 128 && unicode.IsLetter(r):
		return folderKey{rank: 1, text: strings.ToLower(s)}
	case unicode.Is(unicode.Han, r):
		args := pinyin.NewArgs()
		args.Style = pinyin.Normal
		args.Fallback = func(rune, pinyin.Args) []string { return []string{string(r)} }
		var b strings.Builder
		for _, py := range pinyin.Pinyin(s, args) {
			if len(py) > 0 {
				b.WriteString(py[0])
			}
			b.WriteByte(' ')
		}
		return folderKey{rank: 2, text: strings.TrimSpace(b.String())}
	default:
		return folderKey{rank: 3, text: s}
	}
}
