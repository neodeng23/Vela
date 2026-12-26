package naming

import "testing"

func TestDetectProjection(t *testing.T) {
	cases := map[string]string{
		"SAVR-1141_sbs_1080p.mp4":   "stereo_sbs",
		"movie.side-by-side.4k.mkv": "stereo_sbs",
		"clip_tb_180.mp4":           "stereo_tb",
		"foo_360_8k.mp4":            "equirect360",
		"bar_180_x.mp4":             "equirect180",
		"SSIS-589.mp4":              "",
		"ordinary_title_2020.mp4":   "",
		"ab180cd.mp4":               "",
		"VR_TOP-BOTTOM_4k.mp4":      "stereo_tb",
	}
	for name, want := range cases {
		if got := DetectProjection(name); got != want {
			t.Errorf("DetectProjection(%q) = %q, want %q", name, got, want)
		}
	}
}
