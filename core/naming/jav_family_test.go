package naming

import "testing"

func TestParseJAVFamily(t *testing.T) {
	cases := []struct {
		stem   string
		number string
		family string
	}{
		{"259LUXU-1475.mp4", "LUXU-1475", "amateur"},
		{"[300MIUM-1225] 标题.mp4", "MIUM-1225", "amateur"},
		{"200GANA-3268.mp4", "GANA-3268", "amateur"},
		{"SIRO-2522.mp4", "SIRO-2522", "amateur"},
		{"STP-26232.mp4", "STP-26232", "amateur"},
		{"HEYZO-3991.mp4", "HEYZO-3991", "uncensored"},
		{"010126_100.mp4", "010126_100", "uncensored"},
		{"011320-001.mp4", "011320-001", "uncensored"},
		{"n0780.mp4", "N0780", "uncensored"},
		{"MKD-S118.mp4", "MKD-S118", "uncensored"},
		{"SSIS-589.mp4", "SSIS-589", ""},
		{"ABW-220.mp4", "ABW-220", ""},
		{"259LUXU-077.mp4", "LUXU-077", "amateur"},
	}
	for _, c := range cases {
		p := ParseJAV(LibraryJAV, BaseName(c.stem))
		if p.Number != c.number {
			t.Errorf("%s: number = %q, want %q", c.stem, p.Number, c.number)
			continue
		}
		if p.Family != c.family {
			t.Errorf("%s: family = %q, want %q", c.stem, p.Family, c.family)
		}
	}
}
