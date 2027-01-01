// Package mp4check inspects an MP4 file's index (moov) to flag layouts that
// make playback or seeking unreliable.
//
// The checks only need the file head plus the moov box — no media data is
// read. The main check is av-drift: the byte distance between the audio and
// the video sample tables for the same playback moment. A well interleaved
// file keeps the two within a few hundred KB; some files place the audio data
// GBs away from the video data for the same moment.
package mp4check

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
)

// DriftThreshold is the byte distance between the audio and video data for
// one playback moment above which av-drift is reported (5 MiB).
const DriftThreshold = 5 << 20

// RangeReader reads a byte range [off, off+n) of the media file.
type RangeReader interface {
	ReadRange(off, n int64) ([]byte, error)
}

// Issue is one finding. Code is machine readable, Text is the message the UI
// shows verbatim.
type Issue struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

// Check runs every check against the file described by size and r.
// No issues means the file passed.
func Check(size int64, r RangeReader) []Issue {
	if size <= 0 {
		return []Issue{{Code: "moov-unreadable", Text: "文件大小为 0，无法检查"}}
	}
	moov, err := readMoov(size, r)
	if err != nil {
		return []Issue{{Code: "moov-unreadable", Text: "读不到 moov 索引：" + err.Error()}}
	}
	tracks, err := parseMoov(moov)
	if err != nil {
		return []Issue{{Code: "moov-unreadable", Text: "解析 moov 索引失败：" + err.Error()}}
	}
	var issues []Issue
	for _, t := range tracks {
		if t == nil {
			continue
		}
		// The sample tables must agree with each other and with the file size.
		if total := t.stscSampleTotal(); total != t.stszCount {
			issues = append(issues, Issue{
				Code: "index-inconsistent",
				Text: fmt.Sprintf("索引表不一致：%s 轨 stsc 描述 %d 个样本，stsz 记录 %d 个", t.handler, total, t.stszCount),
			})
		}
		if idx, off, length, bad := t.chunkOutside(size); bad {
			issues = append(issues, Issue{
				Code: "chunk-out-of-range",
				Text: fmt.Sprintf("数据块越界：%s 轨第 %d 个数据块（偏移 %d，长度 %d）超出文件大小 %d", t.handler, idx, off, length, size),
			})
		}
	}
	video := trackOf(tracks, "vide")
	audio := trackOf(tracks, "soun")
	if video == nil {
		issues = append(issues, Issue{Code: "no-video", Text: "文件里没有视频轨"})
	}
	if audio == nil {
		issues = append(issues, Issue{Code: "no-audio", Text: "文件里没有音轨"})
	}
	if video != nil && audio != nil {
		if it := avDrift(video, audio); it != nil {
			issues = append(issues, *it)
		}
	}
	return issues
}

// ---------------------------------------------------------------------------
// box scanning / moov
// ---------------------------------------------------------------------------

const (
	headProbeStart = 64 << 10
	headProbeMax   = 1 << 20
	moovMaxSize    = 512 << 20
)

// boxHeader parses one box header at the start of b.
// size==0 (box reaches EOF) is returned as size 0 with ok=true when hdr fits.
func boxHeader(b []byte) (size int64, typ string, hdr int64, ok bool) {
	if len(b) < 8 {
		return 0, "", 0, false
	}
	size = int64(binary.BigEndian.Uint32(b[0:4]))
	typ = string(b[4:8])
	hdr = 8
	switch size {
	case 0:
		// to end of file; the caller decides what that means
		return 0, typ, 8, true
	case 1:
		if len(b) < 16 {
			return 0, "", 0, false
		}
		size = int64(binary.BigEndian.Uint64(b[8:16]))
		hdr = 16
	}
	if size < hdr {
		return 0, "", 0, false
	}
	return size, typ, hdr, true
}

// locateMoov finds the moov box: in front (faststart) or right after mdat.
func locateMoov(size int64, r RangeReader) (off, length int64, err error) {
	probe := int64(headProbeStart)
	for {
		if probe > size {
			probe = size
		}
		head, err := r.ReadRange(0, probe)
		if err != nil {
			return 0, 0, err
		}
		pos := int64(0)
		for pos+8 <= int64(len(head)) {
			sz, typ, _, ok := boxHeader(head[pos:])
			if !ok {
				return 0, 0, errors.New("box 头损坏")
			}
			switch typ {
			case "moov":
				return pos, sz, nil
			case "mdat":
				if sz == 0 {
					return 0, 0, errors.New("mdat 一直延伸到文件尾，后面没有 moov")
				}
				end := pos + sz
				if end >= size {
					return 0, 0, errors.New("mdat 之后没有 moov")
				}
				// moov normally follows mdat immediately
				n := int64(16)
				if end+n > size {
					n = size - end
				}
				buf, err := r.ReadRange(end, n)
				if err != nil {
					return 0, 0, err
				}
				sz2, typ2, _, ok2 := boxHeader(buf)
				if !ok2 || typ2 != "moov" {
					return 0, 0, errors.New("mdat 之后没有 moov")
				}
				return end, sz2, nil
			}
			if sz == 0 {
				return 0, 0, errors.New("找不到 moov box")
			}
			pos += sz
		}
		if probe >= size || probe >= headProbeMax {
			return 0, 0, errors.New("找不到 moov box")
		}
		probe *= 2
		if probe > headProbeMax {
			probe = headProbeMax
		}
	}
}

func readMoov(size int64, r RangeReader) ([]byte, error) {
	off, length, err := locateMoov(size, r)
	if err != nil {
		return nil, err
	}
	if length < 8 || length > moovMaxSize || off+length > size {
		return nil, fmt.Errorf("moov 大小异常（%d 字节，位于 %d，文件 %d）", length, off, size)
	}
	buf, err := r.ReadRange(off, length)
	if err != nil {
		return nil, err
	}
	if int64(len(buf)) != length {
		return nil, fmt.Errorf("moov 读取不完整（%d/%d）", len(buf), length)
	}
	return buf, nil
}

type boxRef struct {
	typ  string
	body int
	end  int
}

func childBoxes(buf []byte, start, end int) ([]boxRef, error) {
	var out []boxRef
	pos := start
	for pos+8 <= end {
		sz := int(binary.BigEndian.Uint32(buf[pos:]))
		hdr := 8
		if sz == 1 {
			if pos+16 > end {
				return nil, errors.New("box 截断")
			}
			sz64 := binary.BigEndian.Uint64(buf[pos+8:])
			if sz64 > uint64(end-pos) {
				return nil, errors.New("box 越界")
			}
			sz = int(sz64)
			hdr = 16
		} else if sz == 0 {
			sz = end - pos
		}
		if sz < hdr || pos+sz > end {
			return nil, errors.New("box 尺寸异常")
		}
		out = append(out, boxRef{typ: string(buf[pos+4 : pos+8]), body: pos + hdr, end: pos + sz})
		pos += sz
	}
	return out, nil
}

func firstChild(buf []byte, start, end int, typ string) (boxRef, bool, error) {
	boxes, err := childBoxes(buf, start, end)
	if err != nil {
		return boxRef{}, false, err
	}
	for _, b := range boxes {
		if b.typ == typ {
			return b, true, nil
		}
	}
	return boxRef{}, false, nil
}

// walk returns the single path child, or false when missing.
func walk(buf []byte, b boxRef, path ...string) (boxRef, bool, error) {
	cur := b
	for _, typ := range path {
		next, ok, err := firstChild(buf, cur.body, cur.end, typ)
		if err != nil || !ok {
			return boxRef{}, false, err
		}
		cur = next
	}
	return cur, true, nil
}

// ---------------------------------------------------------------------------
// track parsing
// ---------------------------------------------------------------------------

type sttsEntry struct{ count, delta uint32 }
type stscEntry struct{ firstChunk, samplesPerChunk uint32 }

type track struct {
	handler    string
	timescale  uint32
	duration   uint64
	stts       []sttsEntry
	stsc       []stscEntry
	stszCount  int64
	stszConst  int64
	sizes      []int64
	chunks     []int64
	parsedOK   bool
	problemMsg string
}

func parseMoov(moov []byte) ([]*track, error) {
	top, err := childBoxes(moov, 0, len(moov))
	if err != nil {
		return nil, err
	}
	var moovBox *boxRef
	for i := range top {
		if top[i].typ == "moov" {
			moovBox = &top[i]
			break
		}
	}
	if moovBox == nil {
		return nil, errors.New("没有 moov box")
	}
	kids, err := childBoxes(moov, moovBox.body, moovBox.end)
	if err != nil {
		return nil, err
	}
	var tracks []*track
	for _, k := range kids {
		if k.typ != "trak" {
			continue
		}
		t, err := parseTrak(moov, k)
		if err != nil {
			return nil, err
		}
		if t != nil {
			tracks = append(tracks, t)
		}
	}
	if len(tracks) == 0 {
		return nil, errors.New("moov 里没有 trak")
	}
	return tracks, nil
}

func parseTrak(buf []byte, trak boxRef) (*track, error) {
	mdia, ok, err := firstChild(buf, trak.body, trak.end, "mdia")
	if err != nil || !ok {
		return nil, err
	}
	mdhd, ok, err := firstChild(buf, mdia.body, mdia.end, "mdhd")
	if err != nil || !ok {
		return nil, err
	}
	t := &track{}
	// mdhd: version/flags(4) creation(4|8) modification(4|8) timescale(4) duration(4|8)
	if mdhd.body+4 > mdhd.end {
		return nil, errors.New("mdhd 截断")
	}
	switch buf[mdhd.body] {
	case 1:
		if mdhd.body+32 > mdhd.end {
			return nil, errors.New("mdhd 截断")
		}
		t.timescale = binary.BigEndian.Uint32(buf[mdhd.body+20:])
		t.duration = binary.BigEndian.Uint64(buf[mdhd.body+24:])
	default:
		if mdhd.body+20 > mdhd.end {
			return nil, errors.New("mdhd 截断")
		}
		t.timescale = binary.BigEndian.Uint32(buf[mdhd.body+12:])
		t.duration = uint64(binary.BigEndian.Uint32(buf[mdhd.body+16:]))
	}
	if hdlr, ok, err := firstChild(buf, mdia.body, mdia.end, "hdlr"); err != nil {
		return nil, err
	} else if ok && hdlr.body+12 <= hdlr.end {
		t.handler = string(buf[hdlr.body+8 : hdlr.body+12])
	}
	stbl, ok, err := walk(buf, mdia, "minf", "stbl")
	if err != nil {
		return nil, err
	}
	if !ok {
		return t, nil
	}
	kids, err := childBoxes(buf, stbl.body, stbl.end)
	if err != nil {
		return nil, err
	}
	for _, b := range kids {
		switch b.typ {
		case "stts":
			if b.body+8 > b.end {
				continue
			}
			n := int(binary.BigEndian.Uint32(buf[b.body+4:]))
			if n < 0 || b.body+8+n*8 > b.end {
				return nil, errors.New("stts 截断")
			}
			t.stts = make([]sttsEntry, 0, n)
			for i := 0; i < n; i++ {
				off := b.body + 8 + i*8
				t.stts = append(t.stts, sttsEntry{
					count: binary.BigEndian.Uint32(buf[off:]),
					delta: binary.BigEndian.Uint32(buf[off+4:]),
				})
			}
		case "stsc":
			if b.body+8 > b.end {
				continue
			}
			n := int(binary.BigEndian.Uint32(buf[b.body+4:]))
			if n < 0 || b.body+8+n*12 > b.end {
				return nil, errors.New("stsc 截断")
			}
			t.stsc = make([]stscEntry, 0, n)
			for i := 0; i < n; i++ {
				off := b.body + 8 + i*12
				t.stsc = append(t.stsc, stscEntry{
					firstChunk:      binary.BigEndian.Uint32(buf[off:]),
					samplesPerChunk: binary.BigEndian.Uint32(buf[off+4:]),
				})
			}
		case "stsz":
			if b.body+12 > b.end {
				continue
			}
			constSize := int64(binary.BigEndian.Uint32(buf[b.body+4:]))
			count := int64(binary.BigEndian.Uint32(buf[b.body+8:]))
			t.stszConst = constSize
			t.stszCount = count
			if constSize == 0 {
				if count < 0 || int64(b.body+12)+count*4 > int64(b.end) {
					return nil, errors.New("stsz 截断")
				}
				t.sizes = make([]int64, count)
				for i := int64(0); i < count; i++ {
					off := b.body + 12 + int(i)*4
					t.sizes[i] = int64(binary.BigEndian.Uint32(buf[off:]))
				}
			}
		case "stco":
			if b.body+8 > b.end {
				continue
			}
			n := int(binary.BigEndian.Uint32(buf[b.body+4:]))
			if n < 0 || b.body+8+n*4 > b.end {
				return nil, errors.New("stco 截断")
			}
			t.chunks = make([]int64, 0, n)
			for i := 0; i < n; i++ {
				off := b.body + 8 + i*4
				t.chunks = append(t.chunks, int64(binary.BigEndian.Uint32(buf[off:])))
			}
		case "co64":
			if b.body+8 > b.end {
				continue
			}
			n := int(binary.BigEndian.Uint32(buf[b.body+4:]))
			if n < 0 || b.body+8+n*8 > b.end {
				return nil, errors.New("co64 截断")
			}
			t.chunks = make([]int64, 0, n)
			for i := 0; i < n; i++ {
				off := b.body + 8 + i*8
				t.chunks = append(t.chunks, int64(binary.BigEndian.Uint64(buf[off:])))
			}
		}
	}
	t.parsedOK = true
	return t, nil
}

func trackOf(tracks []*track, handler string) *track {
	for _, t := range tracks {
		if t.handler == handler {
			return t
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// sample tables
// ---------------------------------------------------------------------------

func (t *track) sampleSize(i int64) int64 {
	if t.stszConst > 0 {
		return t.stszConst
	}
	if i < 0 || i >= int64(len(t.sizes)) {
		return 0
	}
	return t.sizes[i]
}

// stscSampleTotal is the sample count the stsc table describes.
func (t *track) stscSampleTotal() int64 {
	var total int64
	nChunks := int64(len(t.chunks))
	for k, e := range t.stsc {
		next := nChunks + 1
		if k+1 < len(t.stsc) {
			next = int64(t.stsc[k+1].firstChunk)
		}
		if next < int64(e.firstChunk) {
			continue
		}
		total += (next - int64(e.firstChunk)) * int64(e.samplesPerChunk)
	}
	return total
}

// chunkOutside reports the first chunk whose data does not fit in the file.
func (t *track) chunkOutside(size int64) (idx, off, length int64, bad bool) {
	var sample int64
	for ci, chunkOff := range t.chunks {
		var spc int64
		// find the stsc entry covering chunk ci+1 (1-based)
		for k := len(t.stsc) - 1; k >= 0; k-- {
			if int64(t.stsc[k].firstChunk) <= int64(ci)+1 {
				spc = int64(t.stsc[k].samplesPerChunk)
				break
			}
		}
		var bytes int64
		for j := int64(0); j < spc; j++ {
			bytes += t.sampleSize(sample + j)
		}
		if chunkOff < 0 || chunkOff > size || chunkOff+bytes > size {
			return int64(ci), chunkOff, bytes, true
		}
		sample += spc
	}
	return 0, 0, 0, false
}

// sampleIndexAt maps a playback time (seconds) to the sample index.
func (t *track) sampleIndexAt(sec float64) int64 {
	if t.timescale == 0 {
		return 0
	}
	target := sec * float64(t.timescale)
	acc := 0.0
	idx := int64(0)
	for _, e := range t.stts {
		span := float64(e.count) * float64(e.delta)
		if target < acc+span {
			if e.delta == 0 {
				return idx
			}
			return idx + int64((target-acc)/float64(e.delta))
		}
		acc += span
		idx += int64(e.count)
	}
	if t.stszCount > 0 {
		return t.stszCount - 1
	}
	return 0
}

// sampleOffset returns the byte offset of sample idx in the file.
func (t *track) sampleOffset(idx int64) (int64, bool) {
	var s int64
	nChunks := int64(len(t.chunks))
	for k, e := range t.stsc {
		next := nChunks + 1
		if k+1 < len(t.stsc) {
			next = int64(t.stsc[k+1].firstChunk)
		}
		if next < int64(e.firstChunk) || e.samplesPerChunk == 0 {
			continue
		}
		cnt := (next - int64(e.firstChunk)) * int64(e.samplesPerChunk)
		if idx < s+cnt {
			ci := int64(e.firstChunk) - 1 + (idx-s)/int64(e.samplesPerChunk)
			if ci < 0 || ci >= nChunks {
				return 0, false
			}
			within := (idx - s) % int64(e.samplesPerChunk)
			first := idx - within
			off := t.chunks[ci]
			for j := first; j < idx; j++ {
				off += t.sampleSize(j)
			}
			return off, true
		}
		s += cnt
	}
	return 0, false
}

// ---------------------------------------------------------------------------
// av-drift
// ---------------------------------------------------------------------------

func avDrift(video, audio *track) *Issue {
	if video.timescale == 0 || video.duration == 0 {
		return nil
	}
	dur := float64(video.duration) / float64(video.timescale)
	if dur <= 0 {
		return nil
	}
	worst := 0.0
	worstPct := 0
	for _, f := range []float64{0.1, 0.5, 0.9} {
		vi := video.sampleIndexAt(dur * f)
		ai := audio.sampleIndexAt(dur * f)
		vo, ok1 := video.sampleOffset(vi)
		ao, ok2 := audio.sampleOffset(ai)
		if !ok1 || !ok2 {
			return nil
		}
		diff := float64(ao - vo)
		if math.Abs(diff) > math.Abs(worst) {
			worst = diff
			worstPct = int(math.Round(f * 100))
		}
	}
	if math.Abs(worst) <= DriftThreshold {
		return nil
	}
	return &Issue{
		Code: "av-drift",
		Text: fmt.Sprintf("音视频错位：时长 %d%% 处相差 %s（正常应 < 1 MB）→ 播放/拖进度条会反复重连、很卡，建议重新封装或换片源。",
			worstPct, humanBytes(int64(math.Abs(worst)))),
	}
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return trimFloat(float64(n)/(1<<30)) + " GB"
	case n >= 1<<20:
		return trimFloat(float64(n)/(1<<20)) + " MB"
	case n >= 1<<10:
		return trimFloat(float64(n)/(1<<10)) + " KB"
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func trimFloat(v float64) string {
	s := fmt.Sprintf("%.1f", v)
	s = strings.TrimSuffix(s, ".0")
	return s
}
