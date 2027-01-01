package mp4check

import (
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Synthetic MP4 builder for tests
// ---------------------------------------------------------------------------

type trackSpec struct {
	handler   string
	timescale uint32
	mdhdV1    bool
	deltas    []uint32 // per sample
	sizes     []uint32 // per sample (ignored when constSize > 0)
	constSize uint32   // stsz sample_size field (0 = per-sample sizes)
	chunks    []uint64 // chunk offsets (one chunk per sample in these fixtures)
	co64      bool
	stszCount int64 // override the stsz sample count (0 = len(sizes))
}

func cat(parts ...[]byte) []byte {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	out := make([]byte, 0, n)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func b32(v uint32) []byte {
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, v)
	return b
}

func b64(v uint64) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint64(b, v)
	return b
}

func mkbox(typ string, parts ...[]byte) []byte {
	body := cat(parts...)
	return cat(b32(uint32(8+len(body))), []byte(typ), body)
}

func (t trackSpec) trak() []byte {
	var dur uint64
	for _, d := range t.deltas {
		dur += uint64(d)
	}
	var mdhd []byte
	if t.mdhdV1 {
		mdhd = mkbox("mdhd", []byte{1, 0, 0, 0}, make([]byte, 16), b32(t.timescale), b64(dur), []byte{0x55, 0xc4, 0, 0})
	} else {
		mdhd = mkbox("mdhd", []byte{0, 0, 0, 0}, make([]byte, 8), b32(t.timescale), b32(uint32(dur)), []byte{0x55, 0xc4, 0, 0})
	}
	hdlr := mkbox("hdlr", b32(0), b32(0), []byte(t.handler), make([]byte, 12), []byte{0})

	var sttsParts [][]byte
	sttsParts = append(sttsParts, b32(0), b32(uint32(len(t.deltas))))
	for _, d := range t.deltas {
		sttsParts = append(sttsParts, b32(1), b32(d))
	}
	stts := mkbox("stts", sttsParts...)

	stsc := mkbox("stsc", b32(0), b32(1), b32(1), b32(1), b32(1))

	count := int64(len(t.sizes))
	if t.stszCount > 0 {
		count = t.stszCount
	}
	var stszParts [][]byte
	stszParts = append(stszParts, b32(0), b32(t.constSize), b32(uint32(count)))
	if t.constSize == 0 {
		for _, s := range t.sizes {
			stszParts = append(stszParts, b32(s))
		}
	}
	stsz := mkbox("stsz", stszParts...)

	var stco []byte
	if t.co64 {
		var parts [][]byte
		parts = append(parts, b32(0), b32(uint32(len(t.chunks))))
		for _, c := range t.chunks {
			parts = append(parts, b64(c))
		}
		stco = mkbox("co64", parts...)
	} else {
		var parts [][]byte
		parts = append(parts, b32(0), b32(uint32(len(t.chunks))))
		for _, c := range t.chunks {
			parts = append(parts, b32(uint32(c)))
		}
		stco = mkbox("stco", parts...)
	}
	stbl := mkbox("stbl", stts, stsc, stsz, stco)
	minf := mkbox("minf", stbl)
	mdia := mkbox("mdia", mdhd, hdlr, minf)
	return mkbox("trak", mdia)
}

// buildMP4 assembles ftyp + mdat + moov. mdatLen is the size of the mdat
// payload so chunk offsets can point anywhere inside it. When faststart is
// true the moov box is placed before mdat instead.
func buildMP4(video, audio *trackSpec, mdatLen int, faststart, largeMdat bool) []byte {
	ftyp := mkbox("ftyp", []byte("isom"), b32(0x200), []byte("isomiso2mp41"))
	var moovParts [][]byte
	if video != nil {
		moovParts = append(moovParts, video.trak())
	}
	if audio != nil {
		moovParts = append(moovParts, audio.trak())
	}
	moov := mkbox("moov", moovParts...)
	mdat := mkbox("mdat", make([]byte, mdatLen))
	if largeMdat {
		// 64-bit largesize: size field 1 + 8-byte size after the type.
		body := cat(b32(1), []byte("mdat"), b64(uint64(16+mdatLen)), make([]byte, mdatLen))
		mdat = body
	}
	if faststart {
		return cat(ftyp, moov, mdat)
	}
	return cat(ftyp, mdat, moov)
}

type memReader struct{ b []byte }

func (m memReader) ReadRange(off, n int64) ([]byte, error) {
	if off < 0 || n < 0 || off >= int64(len(m.b)) {
		return nil, errShortRange{off, n, int64(len(m.b))}
	}
	end := off + n
	if end > int64(len(m.b)) {
		end = int64(len(m.b))
	}
	return m.b[off:end], nil
}

type errShortRange struct{ off, n, size int64 }

func (e errShortRange) Error() string {
	return fmt.Sprintf("short range %d+%d > %d", e.off, e.n, e.size)
}

func codes(issues []Issue) []string {
	out := make([]string, len(issues))
	for i, it := range issues {
		out[i] = it.Code
	}
	return out
}

func hasCode(issues []Issue, code string) bool {
	for _, it := range issues {
		if it.Code == code {
			return true
		}
	}
	return false
}

const dataStart = 44 // ftyp(28) + mdat header(16 when largesize) or 8... computed per case below

// standardTracks returns a good interleaved pair of tracks and the mdat size.
// Chunk n of video sits at 1000*n; audio right after it at 1000*n+500.
func standardTracks(videoMDHDV1 bool) (video, audio *trackSpec, mdatLen int) {
	const base = 100
	video = &trackSpec{
		handler: "vide", timescale: 1000, mdhdV1: videoMDHDV1,
		deltas: []uint32{1000, 1000, 1000, 1000},
		sizes:  []uint32{400, 400, 400, 400},
	}
	audio = &trackSpec{
		handler: "soun", timescale: 48000,
		deltas: []uint32{48000, 48000, 48000, 48000},
		sizes:  []uint32{50, 50, 50, 50},
	}
	for i := uint64(0); i < 4; i++ {
		video.chunks = append(video.chunks, base+i*1000)
		audio.chunks = append(audio.chunks, base+i*1000+500)
	}
	return video, audio, 8000
}

func TestCheckGoodFile(t *testing.T) {
	v, a, mdat := standardTracks(false)
	data := buildMP4(v, a, mdat, false, false)
	if got := Check(int64(len(data)), memReader{data}); len(got) != 0 {
		t.Fatalf("good file issues = %+v", got)
	}
}

func TestCheckFaststartAndLargeMdat(t *testing.T) {
	v, a, mdat := standardTracks(false)
	// faststart: moov in front.
	fs := buildMP4(v, a, mdat, true, false)
	if got := Check(int64(len(fs)), memReader{fs}); len(got) != 0 {
		t.Fatalf("faststart issues = %+v", got)
	}
	// 64-bit mdat largesize.
	lm := buildMP4(v, a, mdat, false, true)
	if got := Check(int64(len(lm)), memReader{lm}); len(got) != 0 {
		t.Fatalf("large mdat issues = %+v", got)
	}
}

func TestCheckMDHDVersion1(t *testing.T) {
	v, a, mdat := standardTracks(true)
	data := buildMP4(v, a, mdat, false, false)
	if got := Check(int64(len(data)), memReader{data}); len(got) != 0 {
		t.Fatalf("mdhd v1 issues = %+v (timescale must be read as 4 bytes)", got)
	}
}

func TestCheckAVDrift(t *testing.T) {
	v, a, mdat := standardTracks(false)
	// Push the audio data 6 MiB past the video data while staying in the file.
	const shift = 6 << 20
	for i := range a.chunks {
		a.chunks[i] += shift
	}
	data := buildMP4(v, a, mdat+shift+1000, false, false)
	got := Check(int64(len(data)), memReader{data})
	if !hasCode(got, "av-drift") {
		t.Fatalf("issues = %+v, want av-drift", got)
	}
	for _, it := range got {
		if it.Code == "av-drift" && !strings.Contains(it.Text, "音视频错位") {
			t.Errorf("av-drift text = %q", it.Text)
		}
	}
}

func TestCheckMissingTracks(t *testing.T) {
	v, _, mdat := standardTracks(false)
	onlyVideo := buildMP4(v, nil, mdat, false, false)
	if got := Check(int64(len(onlyVideo)), memReader{onlyVideo}); !hasCode(got, "no-audio") {
		t.Fatalf("video-only issues = %+v, want no-audio", got)
	}
	_, a, _ := standardTracks(false)
	onlyAudio := buildMP4(nil, a, mdat, false, false)
	if got := Check(int64(len(onlyAudio)), memReader{onlyAudio}); !hasCode(got, "no-video") {
		t.Fatalf("audio-only issues = %+v, want no-video", got)
	}
}

func TestCheckIndexInconsistent(t *testing.T) {
	v, a, mdat := standardTracks(false)
	v.stszCount = 3 // stsc describes 4 samples, stsz records 3
	data := buildMP4(v, a, mdat, false, false)
	got := Check(int64(len(data)), memReader{data})
	if !hasCode(got, "index-inconsistent") {
		t.Fatalf("issues = %+v, want index-inconsistent", got)
	}
}

func TestCheckChunkOutOfRange(t *testing.T) {
	v, a, mdat := standardTracks(false)
	a.chunks[len(a.chunks)-1] = 1 << 30 // way beyond the file
	data := buildMP4(v, a, mdat, false, false)
	got := Check(int64(len(data)), memReader{data})
	if !hasCode(got, "chunk-out-of-range") {
		t.Fatalf("issues = %+v, want chunk-out-of-range", got)
	}
}

func TestCheckCo64AndConstSize(t *testing.T) {
	v, a, mdat := standardTracks(false)
	v.co64 = true
	v.constSize = 400
	v.sizes = nil
	v.stszCount = 4
	data := buildMP4(v, a, mdat, false, false)
	if got := Check(int64(len(data)), memReader{data}); len(got) != 0 {
		t.Fatalf("co64/const-size issues = %+v", got)
	}
}

func TestCheckMoovUnreadable(t *testing.T) {
	garbage := make([]byte, 4096)
	copy(garbage[4:], "notmp4xx")
	if got := Check(int64(len(garbage)), memReader{garbage}); !hasCode(got, "moov-unreadable") {
		t.Fatalf("garbage issues = %+v, want moov-unreadable", got)
	}
	if got := Check(0, memReader{}); !hasCode(got, "moov-unreadable") {
		t.Fatalf("zero size issues = %+v, want moov-unreadable", got)
	}
}
