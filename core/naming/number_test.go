package naming

import (
	"bufio"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseNumberFromTextCorpus(t *testing.T) {
	path := filepath.Join("testdata", "movie_number_corpus.txt")
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open corpus: %v", err)
	}
	defer f.Close()

	type testCase struct {
		line     int
		filename string
		expected string
	}
	var cases []testCase
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		filename, expected, ok := strings.Cut(line, "\t")
		if !ok {
			t.Fatalf("corpus line %d: missing tab", lineNo)
		}
		cases = append(cases, testCase{lineNo, filename, expected})
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan corpus: %v", err)
	}
	if len(cases) != 956 {
		t.Fatalf("corpus loaded %d cases, want 956", len(cases))
	}
	for _, tc := range cases {
		if got := ParseNumberFromText(tc.filename); got != tc.expected {
			t.Errorf("line %d: ParseNumberFromText(%q) = %q, want %q", tc.line, tc.filename, got, tc.expected)
		}
	}
}

func TestParseNumberFromTextDirected(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		// 字母番号连字符形态
		{"letter dash", "abc-123.mp4", "ABC-123"},
		{"letter no dash", "SSIS00123", "SSIS-123"},
		{"letter no dash lowercase", "dvmm206", "DVMM-206"},
		// 纯数字番号保留分隔符
		{"numeric underscore", "122124_001-1080p.mp4", "122124_001"},
		{"numeric hyphen", "Caribbeancom 122124-001", "122124-001"},
		{"numeric two digit part underscore", "010116_01.mp4", "010116_01"},
		{"numeric two digit part hyphen", "020317-01-10musume-1080p.mp4", "020317-01"},
		// FC2 折叠
		{"fc2 no dash", "FC2PPV-1234567", "FC2-1234567"},
		{"fc2 ppv dash", "FC2-PPV-1234567", "FC2-1234567"},
		{"fc2 ppv underscore", "FC2PPV_1234567", "FC2-1234567"},
		// 域名噪音
		{"domain noise", "hjd2048.com-0602meyd424", "MEYD-424"},
		{"glued watermark", "4k2.meabf-391.mp4", "ABF-391"},
		{"glued watermark mida", "4k2.memida-455.mp4", "MIDA-455"},
		{"glued watermark path", "4k2.meabf-391.mp4 abf-391/4k2.meabf-391.mp4", "ABF-391"},
		{"glued watermark com", "4k2.comabf-391.mp4", "ABF-391"},
		{"glued watermark me prefix", "4k2.memeyd-424.mp4", "MEYD-424"},
		{"glued watermark requires sep", "4k2.meyd424.mp4", "MEYD-424"},
		{"longer word not boundary", "x.memories123.mp4", "MEMORIES-123"},
		// 水印残片后紧跟番号
		{
			"watermark punctuation ngod",
			"[4096社区 www.0621dz.cn[.NGOD-253 保健室のひと妻 徹夜の看病後に学生たちの逞しい身体に翻弄される 波多野結衣.mp4",
			"NGOD-253",
		},
		{
			"watermark punctuation aoz",
			"[4096社区 www.0621dz.cn].AOZ-314 一人暮らしの美人OLだけを狙った尾行押し込み鬼畜レ●プ映像.mp4",
			"AOZ-314",
		},
		// 短系列左边界
		{"short n boundary adn", "adn00277.mp4", "ADN-277"},
		{"watermark tag chn", "118chn00037hhb_000.mp4", "CHN-037"},
		{"short n series", "n0646.mp4", "N0646"},
		// 数字对左边界
		{"numeric pair digit boundary", "FC2-1743979-463fb7/FC2-PPV-1743979 我和清纯的她约会了", "FC2-1743979"},
		// 压制组水印
		{"source tag before fps", "hhd800.com@midv00574hhb_60fps", "MIDV-574"},
		// z 后缀
		{"z suffix ssis", "SSIS-001Z.mp4", "SSIS-001Z"},
		{"z suffix aoz", "AOZ-313Z.mp4", "AOZ-313Z"},
		{"z suffix ibw", "IBW-478z.mp4", "IBW-478Z"},
		// 平台数字前缀剥离
		{"prefix luxu", "259LUXU-077.mp4", "LUXU-077"},
		{"prefix luxu bracket", "[259LUXU-077] xxx", "LUXU-077"},
		{"prefix simm", "345simm_729", "SIMM-729"},
		{"prefix gana", "200GANA-2800", "GANA-2800"},
		{"prefix mium", "300MIUM-100", "MIUM-100"},
		{"prefix scute", "229SCUTE-1014", "SCUTE-1014"},
		{"prefix hmnf", "001HMNF-063.mp4", "HMNF-063"},
		{"prefix sybi", "107SYBI-010.mp4", "SYBI-010"},
		{"prefix abp", "118ABP-821.mp4", "ABP-821"},
		{"prefix chn", "118CHN-037.mp4", "CHN-037"},
		{"prefix sm", "259SM-001", "SM-001"},
		// 数字属于番号本体的特例系列
		{"intrinsic 24id", "24ID-062", "24ID-062"},
		{"intrinsic 30id", "30id-007", "30ID-007"},
		{"intrinsic 14id", "14ID-009", "14ID-009"},
		{"intrinsic 91cm", "91CM-245", "91CM-245"},
		{"intrinsic id", "ID-062", "ID-062"},
		// 站点日期与年份前缀
		{"date prefix dash", "0602meyd-424", "MEYD-424"},
		{"date prefix glued", "0602meyd424", "MEYD-424"},
		{"date prefix october", "1015meyd-424", "MEYD-424"},
		{"date prefix december", "1225ssis-001", "SSIS-001"},
		{"year prefix", "2024ssis-001", "SSIS-001"},
		// 视频参数不劫持番号
		{"params fps", "IPX-473_60fps_1080p.mp4", "IPX-473"},
		{"params bracket", "IPX-473 [60FPS_1080P].mp4", "IPX-473"},
		{"params bitrate", "ABP-821_10bit_265.mp4", "ABP-821"},
		{"params relative path", "SSIS-001.mp4 60fps_1080p/SSIS-001.mp4", "SSIS-001"},
		// 老系列规则左边界
		{"legacy vosm", "VOSM-051", "VOSM-051"},
		{"legacy esm", "ESM-019", "ESM-019"},
		{"legacy somsm", "SOMSM-006", "SOMSM-006"},
		{"legacy sm", "SM-051", "SM-051"},
		{"legacy mkbd date prefix", "0602mkbd-s143.mp4", "MKBD-S143"},
		{"legacy s2mbd date prefix", "0602s2mbd-007.mp4", "S2MBD-007"},
		// 3DSVR
		{"3dsvr plain", "3DSVR-1846", "3DSVR-1846"},
		{"3dsvr padded", "3DSVR-0123", "3DSVR-0123"},
		{"3dsvr cid", "13dsvr01846", "3DSVR-1846"},
		{"3dsvr cid trim", "13dsvr00817", "3DSVR-817"},
		{"3dsvr watermark", "4k2.me3dsvr-1846.mp4", "3DSVR-1846"},
		{"dsvr", "dsvr01846", "DSVR-1846"},
		{"dsvr zero fill", "DSVR00054", "DSVR-054"},
		{"dsvr kept zero", "DSVR0374", "DSVR-0374"},
		{"dsvr too long", "DSVR012345", ""},
		{"sodsvr long series", "SODSVR-0003", "SODSVR-0003"},
		// 3D 光盘系列
		{"3d disc mcb3dbd", "3D-MCB3DBD-25", "3D-MCB3DBD-25"},
		{"3d disc no prefix", "MCB3DBD-25", "MCB3DBD-25"},
		{"3d disc cw3d2dbd", "3D-CW3D2DBD-29", "3D-CW3D2DBD-29"},
		{"3d disc sm3d2dbd", "SM3D2DBD-06.mp4", "SM3D2DBD-06"},
		// 解析不出
		{"unparseable", "random words", ""},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseNumberFromText(tc.input); got != tc.want {
				t.Errorf("ParseNumberFromText(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestNormalizeNumber(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"  abc-123 ", "ABC-123"},
		{"ABC 123", "ABC123"},
		{"ABC_123", "ABC-123"},
		{"072625_001", "072625_001"},
		{"072625-001", "072625-001"},
		{"1_22", "1_22"},
		{"1-22", "1-22"},
		{"FC2-PPV-1234567", "FC2-1234567"},
		{"FC2PPV-1234567", "FC2-1234567"},
		{"FC2_1234567", "FC2-1234567"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := NormalizeNumber(tc.input); got != tc.want {
			t.Errorf("NormalizeNumber(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestNumberLookupValues(t *testing.T) {
	cases := []struct {
		input string
		want  []string
	}{
		{"072625_001", []string{"072625_001"}},
		{"072625-001", []string{"072625-001"}},
		{" n0646 ", []string{"N0646"}},
		{"heydouga-4030-1717", []string{"HEYDOUGA-4030-1717", "HEYDOUGA_4030_1717"}},
		{"ABC123", []string{"ABC123"}},
		{
			"FC2-1234567",
			[]string{
				"FC2-1234567",
				"FC2_1234567",
				"FC2-PPV-1234567",
				"FC2_PPV_1234567",
				"FC2PPV-1234567",
				"FC2PPV_1234567",
			},
		},
		{
			"FC2-PPV-1234567",
			[]string{
				"FC2-PPV-1234567",
				"FC2_PPV_1234567",
				"FC2-1234567",
				"FC2_1234567",
				"FC2PPV-1234567",
				"FC2PPV_1234567",
			},
		},
		{"", []string{}},
		{"   ", []string{}},
	}
	for _, tc := range cases {
		got := NumberLookupValues(tc.input)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("NumberLookupValues(%q) = %#v, want %#v", tc.input, got, tc.want)
		}
	}
	if got := NumberLookupValues("FC2 - PPV - 5006412"); !containsString(got, "FC2-PPV-5006412") {
		t.Errorf("NumberLookupValues(%q) = %#v, want FC2-PPV-5006412 candidate", "FC2 - PPV - 5006412", got)
	}
}

func TestTextMatchesNumber(t *testing.T) {
	cases := []struct {
		text  string
		num   string
		allow bool
		want  bool
	}{
		{"FC2-PPV-5006412 1080p", "FC2-5006412", true, true},
		{"FC2 5006412 720p", "FC2-PPV-5006412", true, true},
		{"259LUXU-077 1080p", "259LUXU-077", true, true},
		{"LUXU-077 1080p", "259LUXU-077", true, true},
		{"SSNI-001 1080p", "SSNI001", true, true},
		{"HEYZO-0024 1080p", "HEYZO-24", true, true},
		{"072625-001 1080p", "072625_001", true, false},
		{"FC2-PPV-5006413 1080p", "FC2-PPV-5006412", true, false},
		// 不截断带后缀或非标目标番号
		{"ABP-123 1080p", "ABP-123B", true, false},
		{"ABC-123-2 1080p", "ABC-123-1", true, false},
		{"HEYDOUGA-4030-PPV9999 1080p", "HEYDOUGA-4030-PPV2113", true, false},
		{"studio24.09.30.mp4", "studio24.05.12", true, false},
		{"MBD-0001 1080p", "S2MBD-0001", true, false},
		// 解析不出时由 allowUnparsed 决定
		{"untitled release", "SSNI-001", true, true},
		{"untitled release", "SSNI-001", false, false},
		// 字幕配对：纯数字番号保留分隔符
		{"072625_001.srt", "072625_001", false, true},
		{"072625-001.srt", "072625_001", false, false},
		{"072625-001.srt", "072625-001", false, true},
		{"072625_001.srt", "072625-001", false, false},
		{"ABC-123.srt", "ABC_123", false, true},
		{"259LUXU-077.srt", "259LUXU-077", false, true},
	}
	for _, tc := range cases {
		if got := TextMatchesNumber(tc.text, tc.num, tc.allow); got != tc.want {
			t.Errorf("TextMatchesNumber(%q, %q, %v) = %v, want %v", tc.text, tc.num, tc.allow, got, tc.want)
		}
	}
}

func TestClassifyNumber(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"SSIS-001", "standard"},
		{"3DSVR-1846", "standard"},
		{"T28-615", "standard"},
		{"24ID-062", "standard"},
		{"IBW-478z", "standard"},
		{"FC2-PPV-4972378", "fc2"},
		{"fc2-1234567", "fc2"},
		{"FC2PPV-1234567", "fc2"},
		{"072625_001", "uncensored_numeric"},
		{"072625-001", "uncensored_numeric"},
		{"HEYZO-0024", "other"},
		{"HEYDOUGA-4030-2113", "other"},
		{"n0646", "other"},
		{"91CM-245", "other"},
		{"", "other"},
	}
	for _, tc := range cases {
		if got := ClassifyNumber(tc.input); got != tc.want {
			t.Errorf("ClassifyNumber(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}
