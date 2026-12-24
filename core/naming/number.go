// Package naming 提供影片番号的识别与规范化。
//
// 移植自 SakuraMedia 的番号解析规则：按 token 边界匹配，右侧不允许再跟数字，
// 先剥离域名/压制组噪音，特例系列优先于通用规则，通用规则保留片商补零形态。
// 匹配顺序即优先级，先命中先返回。
package naming

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// boundary 描述 Python 规则里的零宽断言（RE2 不支持 lookbehind/lookahead）。
type boundary uint8

const (
	boundNone      boundary = iota
	boundNotLetter          // (?<![a-zA-Z])
	boundNotDigit           // (?<!\d)
	boundNotAlnum           // (?<![a-zA-Z0-9])
)

// rule 是一条番号规则。re 的 group 1 是番号本体，(?!\d) 被改写成尾部消费一个
// 非数字字符（或匹配串尾）的 group 2，用来复现 Python lookahead 失败时的回溯语义；
// 左侧断言由 find 手工校验。formatter 拿到的 m 已把 group 0 还原为番号本体区间。
type rule struct {
	re     *regexp.Regexp
	left   boundary
	format func(text string, m []int) string
}

// notDigitTail 把 Python 的 (?!\d) 改写为消费一个非数字字符或匹配串尾。
// \p{Nd} 对齐 Python str 模式的 \d（Unicode 十进制数字），ASCII 行为与 [0-9] 相同。
const notDigitTail = `(?:[^\p{Nd}]|$)`

func asciiLetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func asciiDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func asciiAlnum(b byte) bool {
	return asciiLetter(b) || asciiDigit(b)
}

// leftBoundaryOK 复现 (?<![...]) 断言：匹配起点之前的字符不在给定集合内。
// 多字节 UTF-8 字符不属于 ASCII 字母/数字集合，只有 (?<!\d) 需要做 Unicode 数字判定。
func leftBoundaryOK(text string, start int, kind boundary) bool {
	if kind == boundNone || start == 0 {
		return true
	}
	if kind == boundNotDigit {
		r, _ := utf8.DecodeLastRuneInString(text[:start])
		return !unicode.IsDigit(r)
	}
	ch := text[start-1]
	if ch >= utf8.RuneSelf {
		return true
	}
	switch kind {
	case boundNotLetter:
		return !asciiLetter(ch)
	case boundNotAlnum:
		return !asciiAlnum(ch)
	}
	return true
}

// find 返回第一条满足左边界断言的匹配。候选失败时从下一字符位置继续搜索，
// 与 Python 正则引擎逐个起点尝试的效果一致。
func (r *rule) find(text string) []int {
	offset := 0
	for offset <= len(text) {
		m := r.re.FindStringSubmatchIndex(text[offset:])
		if m == nil {
			return nil
		}
		for i, idx := range m {
			if idx >= 0 {
				m[i] = idx + offset
			}
		}
		// group 1 是番号本体；group 0 含尾部消费字符，需替换掉。
		full := make([]int, 0, len(m)-2)
		full = append(full, m[2], m[3])
		full = append(full, m[4:]...)
		if leftBoundaryOK(text, full[0], r.left) {
			return full
		}
		_, size := utf8.DecodeRuneInString(text[full[0]:])
		if size < 1 {
			size = 1
		}
		offset = full[0] + size
	}
	return nil
}

// grp 返回从 0 开始的捕获组文本（0 为番号本体整段）；不存在的可选组返回空串。
func grp(text string, m []int, i int) string {
	if 2*i+1 >= len(m) || m[2*i] < 0 {
		return ""
	}
	return text[m[2*i]:m[2*i+1]]
}

// joined 复现 Python 的 _joined：各组转大写后以 joiner 拼接。
func joined(joiner string) func(string, []int) string {
	return func(text string, m []int) string {
		n := len(m)/2 - 1
		parts := make([]string, n)
		for i := 1; i <= n; i++ {
			parts[i-1] = strings.ToUpper(grp(text, m, i))
		}
		return strings.Join(parts, joiner)
	}
}

// trimPairZeros 折叠成对的前导 00（片商补零形态），不足 3 位的补零段原样保留。
// 按字符（rune）计数与切片，对齐 Python 的 len/切片语义。
func trimPairZeros(digits string) string {
	rs := []rune(digits)
	if len(rs) >= 5 && rs[0] == '0' && rs[1] == '0' {
		return string(rs[2:])
	}
	return digits
}

// letterNumber 复现 _letter_number：z/Z 后缀参与番号本体。
func letterNumber(text string, m []int) string {
	suffix := strings.ToUpper(grp(text, m, 3))
	return strings.ToUpper(grp(text, m, 1)) + "-" + trimPairZeros(grp(text, m, 2)) + suffix
}

func threeDSVR(text string, m []int) string {
	digits := trimPairZeros(grp(text, m, 1))
	if rs := []rune(digits); len(rs) == 5 && rs[0] == '0' {
		digits = string(rs[1:])
	}
	return "3DSVR-" + digits
}

func threeDDisc(text string, m []int) string {
	prefix := ""
	if grp(text, m, 1) != "" {
		prefix = "3D-"
	}
	return prefix + strings.ToUpper(grp(text, m, 2)) + "-" + grp(text, m, 3)
}

// rules 与 SakuraMedia 的 MOVIE_NUMBER_PATTERNS 一一对应且顺序一致，先命中先返回。
// 正则开头的 (?i) 对应 Python 的 re.IGNORECASE，未标注的规则保持大小写敏感。
var rules = []rule{
	// FC2PPV-123 / FC2-PPV-123 / FC2 PPV 123 / (FC2)(123) 统一折叠为 FC2-123。
	{
		re:     regexp.MustCompile(`(?i)(FC2[^a-zA-Z0-9]*(?:PPV[^a-zA-Z0-9]*)?(\p{Nd}{1,9}))` + notDigitTail),
		left:   boundNotAlnum,
		format: func(t string, m []int) string { return "FC2-" + grp(t, m, 1) },
	},
	// HEYZO 补零到 4 位。
	{
		re:   regexp.MustCompile(`(?i)(HEYZO[^a-zA-Z0-9]*(?:(?:HD|LT)[^a-zA-Z0-9]*)?(\p{Nd}{1,4}))` + notDigitTail),
		left: boundNotAlnum,
		format: func(t string, m []int) string {
			digits := grp(t, m, 1)
			pad := 4 - utf8.RuneCountInString(digits)
			return "HEYZO-" + strings.Repeat("0", pad) + digits
		},
	},
	// heydouga 三段式。
	{
		re:   regexp.MustCompile(`(?i)((?:HEYDOUGA|HEY)[^a-zA-Z0-9]*(\p{Nd}{4})[^a-zA-Z0-9]*0?(\p{Nd}{3,5}))` + notDigitTail),
		left: boundNotAlnum,
		format: func(t string, m []int) string {
			return "HEYDOUGA-" + grp(t, m, 1) + "-" + grp(t, m, 2)
		},
	},
	// Tokyo-Hot 的 red / sky / ex 系列：番号本身不含横杠。
	{
		re:     regexp.MustCompile(`(?i)((RED\p{Nd}{3}|SKY\p{Nd}{3}|EX\p{Nd}{4}))` + notDigitTail),
		left:   boundNotAlnum,
		format: joined(""),
	},
	// 3DSVR 的 3 是系列名的一部分（含 DMM cid 13dsvr01846）。
	{
		re:     regexp.MustCompile(`(?i)(3DSVR[-_]?(\p{Nd}{3,5}))` + notDigitTail),
		left:   boundNotLetter,
		format: threeDSVR,
	},
	{
		re:     regexp.MustCompile(`(?i)((DSVR)0([1-9]\p{Nd}{3}))` + notDigitTail),
		left:   boundNotLetter,
		format: joined("-"),
	},
	// 以下老系列规则必须有字母左边界，左侧允许数字（兼容日期前缀粘连与 MGS 数字前缀）。
	{
		re:     regexp.MustCompile(`(?i)((XXX)-(AV)-(\p{Nd}+))`),
		left:   boundNotLetter,
		format: joined("-"),
	},
	{
		re:     regexp.MustCompile(`(?i)((LAFB?D?)-(\p{Nd}+))`),
		left:   boundNotLetter,
		format: joined("-"),
	},
	{
		re:     regexp.MustCompile(`(?i)((MISM)-(\p{Nd}+))`),
		left:   boundNotLetter,
		format: joined("-"),
	},
	{
		re:     regexp.MustCompile(`(?i)((MKB?D?)-(S\p{Nd}{2,3}))` + notDigitTail),
		left:   boundNotLetter,
		format: joined("-"),
	},
	{
		re:     regexp.MustCompile(`(?i)((S2MB?D?)[-_]?(\p{Nd}{2,3}))` + notDigitTail),
		left:   boundNotLetter,
		format: joined("-"),
	},
	{
		re:     regexp.MustCompile(`(?i)((CWPB?D?)-(\p{Nd}+))`),
		left:   boundNotLetter,
		format: joined("-"),
	},
	{
		re:     regexp.MustCompile(`(?i)((SMB?D?)-(\p{Nd}+))`),
		left:   boundNotLetter,
		format: joined("-"),
	},
	{
		re:     regexp.MustCompile(`(?i)((MCDV)-(\p{Nd}+))`),
		left:   boundNotLetter,
		format: joined("-"),
	},
	// TMA 的 T28/T38 系列。
	{
		re:     regexp.MustCompile(`(?i)((T[23]8)[-_]?(\p{Nd}{3}))` + notDigitTail),
		left:   boundNotAlnum,
		format: joined("-"),
	},
	// 3D 光盘系列：3D- 前缀写了就保留。
	{
		re: regexp.MustCompile(
			`(?i)((?:(3D)[-_])?(MK3D2DBD|MCB3DBD|CW3D2DBD|CW3D2BD|CW3DBD|SM3D2DBD|SM3DBD|S3DBD)[-_]?(\p{Nd}{1,3}))` + notDigitTail,
		),
		left:   boundNotAlnum,
		format: threeDDisc,
	},
	// IBW 的 z 后缀参与番号本体。
	{
		re:     regexp.MustCompile(`(?i)((IBW)[-_]?(\p{Nd}{2,5})([zZ]?))` + notDigitTail),
		left:   boundNotAlnum,
		format: func(t string, m []int) string { return "IBW-" + grp(t, m, 2) + strings.ToUpper(grp(t, m, 3)) },
	},
	// 素人系数字番号：分隔符本身是片商标识，原样保留。
	{
		re:     regexp.MustCompile(`((\p{Nd}{6})([-_])(\p{Nd}{2,3}))` + notDigitTail),
		left:   boundNotDigit,
		format: joined(""),
	},
	{
		re:     regexp.MustCompile(`(9([a-zA-Z]{3,5})(\p{Nd}{2,3}))` + notDigitTail),
		left:   boundNotAlnum,
		format: joined("-"),
	},
	// 数字属于番号本体的特例系列（TMA 年度 ID、91CM）。
	{
		re:     regexp.MustCompile(`(?i)(((?:14|2[3-9]|30)ID|91CM)[-_](\p{Nd}{2,4}))` + notDigitTail),
		left:   boundNotAlnum,
		format: joined("-"),
	},
	// 通用字母番号：右侧不允许再跟数字，左侧不允许紧跟字母。
	{
		re:     regexp.MustCompile(`(([a-zA-Z]{2,10})[-_](\p{Nd}{2,5})([zZ]?))` + notDigitTail),
		left:   boundNotLetter,
		format: letterNumber,
	},
	{
		re:     regexp.MustCompile(`(([a-zA-Z]{2,10})(\p{Nd}{2,5})([zZ]?))` + notDigitTail),
		left:   boundNotLetter,
		format: letterNumber,
	},
	{
		re:     regexp.MustCompile(`(?i)(([a-zA-Z]{3,5}) (\p{Nd}{2,6}))`),
		left:   boundNotLetter,
		format: joined("-"),
	},
	// Tokyo-Hot 的 n/k 系列（单字母前缀，放在通用规则之后）。
	{
		re:     regexp.MustCompile(`(?i)(([NK]\p{Nd}{4}))` + notDigitTail),
		left:   boundNotAlnum,
		format: joined("-"),
	},
}

// _DOMAIN_PATTERN 的 lookahead 被改写为消费 group 2，group 1 是真正要剥掉的域名。
var domainRe = regexp.MustCompile(
	`(?i)((?:[a-zA-Z0-9]+\.)+(?:com|cn|net|org|gov|edu|me|la|cc|tv|info|xyz|vip|one|app|biz|top|pw|io|co|jp|site|online))` +
		`(?:[^a-zA-Z0-9]|(?:3dsvr|[a-zA-Z]{2,10})[-_]\p{Nd}{2,5}|$)`,
)

// _SOURCE_TAG_PATTERN：压制组水印 hhb / hhb1 / hhb2。
var sourceTagRe = regexp.MustCompile(`(?i)hhb\p{Nd}*`)

// removeDisturb 先剥域名水印再剥压制组标记，等价于 Python 的 remove_disturb。
func removeDisturb(value string) string {
	return sourceTagRe.ReplaceAllString(removeDomains(value), "")
}

// removeDomains 等价于 _DOMAIN_PATTERN.sub("", value)：每个域名只剥掉 group 1，
// 从域名结束处继续扫描（与 re.sub 的推进方式一致）。
func removeDomains(value string) string {
	var b strings.Builder
	offset := 0
	for offset < len(value) {
		m := domainRe.FindStringSubmatchIndex(value[offset:])
		if m == nil {
			break
		}
		start, end := m[2]+offset, m[3]+offset
		b.WriteString(value[offset:start])
		offset = end
	}
	b.WriteString(value[offset:])
	return b.String()
}

// matchRules 取第一条命中的规则。
func matchRules(text string) string {
	for i := range rules {
		r := &rules[i]
		if m := r.find(text); m != nil {
			return r.format(text, m)
		}
	}
	return ""
}

// ParseNumberFromText 从自由文本（文件名、种子名、用户输入）里识别番号，解析不出返回空串。
// 输出是查找键/检索词，不是规范值。
func ParseNumberFromText(value string) string {
	cleaned := removeDisturb(value)
	parsed := matchRules(cleaned)
	if parsed == "" && cleaned != value {
		// 域名剥离可能连带吃掉番号本体（如 UUS75.COM），剥完无果时回退原文。
		parsed = matchRules(value)
	}
	return parsed
}

var (
	numericPairRe = regexp.MustCompile(`^\p{Nd}+[-_]\p{Nd}+$`)
	fc2LookupRe   = regexp.MustCompile(`(?i)^FC2(?:[-_. ]?PPV)?[-_. ]?(\p{Nd}{1,9})$`)
)

// NormalizeNumber 返回番号匹配键；纯数字番号保留分隔符，其他番号沿用宽松匹配。
func NormalizeNumber(value string) string {
	normalized := strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(value)), " ", "")
	if numericPairRe.MatchString(normalized) {
		return normalized
	}
	if m := fc2LookupRe.FindStringSubmatch(normalized); m != nil {
		return "FC2-" + m[1]
	}
	normalized = strings.ReplaceAll(normalized, "_", "-")
	normalized = strings.ReplaceAll(normalized, "PPV-", "")
	return normalized
}

// NumberLookupValues 返回人工输入的等值候选集；纯数字番号不互换分隔符，
// 其他番号先原形后互换，FC2 的 FC2-{id} 与 FC2-PPV-{id} 互相补齐。
func NumberLookupValues(value string) []string {
	stripped := strings.ToUpper(strings.TrimSpace(value))
	if stripped == "" {
		return []string{}
	}
	if numericPairRe.MatchString(stripped) {
		return []string{stripped}
	}
	candidates := []string{stripped}
	for _, swapped := range []string{
		strings.ReplaceAll(stripped, "_", "-"),
		strings.ReplaceAll(stripped, "-", "_"),
	} {
		if !containsString(candidates, swapped) {
			candidates = append(candidates, swapped)
		}
	}
	if m := fc2LookupRe.FindStringSubmatch(strings.ReplaceAll(stripped, " ", "")); m != nil {
		id := m[1]
		for _, variant := range []string{
			"FC2-" + id,
			"FC2_" + id,
			"FC2-PPV-" + id,
			"FC2_PPV_" + id,
			"FC2PPV-" + id,
			"FC2PPV_" + id,
		} {
			if !containsString(candidates, variant) {
				candidates = append(candidates, variant)
			}
		}
	}
	return candidates
}

func containsString(list []string, target string) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}

// allDigits 等价于 Python 的 str.isdigit（ASCII 及 Unicode Nd 数字）。
func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < utf8.RuneSelf {
			if !asciiDigit(byte(r)) {
				return false
			}
			continue
		}
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// canonicalTextMatchKey 将目标番号归一为与 ParseNumberFromText 对齐的比对键。
// 仅当识别规则完整消费到串尾且（如有）仅跳过纯数字平台前缀时才采纳解析结果。
func canonicalTextMatchKey(value string) string {
	stripped := strings.TrimSpace(value)
	if stripped == "" {
		return ""
	}
	for i := range rules {
		r := &rules[i]
		m := r.find(stripped)
		if m == nil {
			continue
		}
		if m[1] == len(stripped) && (m[0] == 0 || allDigits(stripped[:m[0]])) {
			return NormalizeNumber(r.format(stripped, m))
		}
		break
	}
	return NormalizeNumber(stripped)
}

// TextMatchesNumber 判断自由文本（种子标题、文件名、字幕名）是否匹配目标番号。
// 两侧对称经规则归一化；解析不出番号时由 allowUnparsed 决定结果。
func TextMatchesNumber(text, number string, allowUnparsed bool) bool {
	parsed := ParseNumberFromText(text)
	if parsed == "" {
		return allowUnparsed
	}
	return NormalizeNumber(parsed) == canonicalTextMatchKey(number)
}

// otherNumberPrefixes 对应 Python 的 _OTHER_NUMBER_PREFIXES。
var otherNumberPrefixes = []string{
	"HEYZO-", "HEYDOUGA-", "91CM-", "XXX-AV-",
	"LAFBD-", "LAFB-", "LAF-",
	"MKBD-", "MKB-", "MKD-",
	"S2MBD-", "S2MB-", "S2M-",
	"CWPBD-", "CWPB-", "CWP-",
	"SMBD-", "SMB-", "SMD-",
	"MCDV-", "3D-",
	"MK3D2DBD-", "MCB3DBD-", "CW3D2DBD-", "CW3D2BD-", "CW3DBD-",
	"SM3D2DBD-", "SM3DBD-", "S3DBD-",
}

var (
	otherNumberRe = []*regexp.Regexp{
		regexp.MustCompile(`^(?:RED\p{Nd}{3}|SKY\p{Nd}{3}|EX\p{Nd}{4})$`),
		regexp.MustCompile(`^[NK]\p{Nd}{4}$`),
	}
	standardNumberRe = regexp.MustCompile(`^(?:3DSVR|T[23]8|(?:14|2[3-9]|30)ID|(?:\p{Nd}{2,3})?[A-Z]{2,10})-\p{Nd}{1,6}[A-Z]?$`)
)

// ClassifyNumber 按归一化后的番号判定大类，用于元数据源路由。
// 返回 "standard"、"fc2"、"uncensored_numeric" 或 "other"。
func ClassifyNumber(value string) string {
	normalized := NormalizeNumber(value)
	if normalized == "" {
		return "other"
	}
	if strings.HasPrefix(normalized, "FC2-") || normalized == "FC2" {
		return "fc2"
	}
	if numericPairRe.MatchString(normalized) {
		return "uncensored_numeric"
	}
	for _, prefix := range otherNumberPrefixes {
		if strings.HasPrefix(normalized, prefix) {
			return "other"
		}
	}
	for _, re := range otherNumberRe {
		if re.MatchString(normalized) {
			return "other"
		}
	}
	if standardNumberRe.MatchString(normalized) {
		return "standard"
	}
	return "other"
}
