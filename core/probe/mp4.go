package probe

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"path"
	"strings"
)

var errBadBox = errors.New("probe: bad mp4 box")

type mp4BoxHdr struct {
	typ  string
	size int64
	hdr  int64
}

func readBoxHdr(r io.ReaderAt, off, total int64) (mp4BoxHdr, error) {
	var h mp4BoxHdr
	if off+8 > total {
		return h, errBadBox
	}
	var b [16]byte
	if _, err := r.ReadAt(b[:8], off); err != nil {
		return h, err
	}
	size := int64(binary.BigEndian.Uint32(b[:4]))
	h.typ = string(b[4:8])
	h.hdr = 8
	if size == 1 {
		if off+16 > total {
			return h, errBadBox
		}
		if _, err := r.ReadAt(b[8:16], off+8); err != nil {
			return h, err
		}
		size = int64(binary.BigEndian.Uint64(b[8:16]))
		h.hdr = 16
	} else if size == 0 {
		size = total - off
	}
	if size < h.hdr || off+size > total {
		return h, errBadBox
	}
	h.size = size
	return h, nil
}

func probeMP4(src Source) (*Profile, error) {
	if src.R == nil || src.Size < 16 {
		return nil, ErrUnsupported
	}
	moovOff, moovSize, err := findMoov(src.R, src.Size)
	if err != nil {
		return nil, err
	}
	// Very long recordings can carry a large moov (observed ~20 MB); still
	// bounded so a malformed file cannot make us allocate arbitrarily.
	if moovSize > 64<<20 {
		return nil, ErrUnsupported
	}
	moov := make([]byte, moovSize)
	if _, err := src.R.ReadAt(moov, moovOff); err != nil && err != io.EOF {
		return nil, err
	}
	p, err := parseMoov(moov)
	if err != nil {
		return nil, err
	}
	p.Container = containerName(strings.ToLower(path.Ext(src.Name)))
	p.Bitrate = guessBitrate(src.Size, p.DurationSec)
	return p, nil
}

// findMoov walks the top-level boxes arithmetically (mdat is skipped, never
// read); if that fails it searches the last 1 MiB for a trailing moov box.
func findMoov(r io.ReaderAt, total int64) (int64, int64, error) {
	for off := int64(0); off+8 <= total; {
		h, err := readBoxHdr(r, off, total)
		if err != nil {
			break
		}
		if h.typ == "moov" {
			return off, h.size, nil
		}
		off += h.size
	}
	const win = int64(1 << 20)
	ts := total - win
	if ts < 0 {
		ts = 0
	}
	buf := make([]byte, total-ts)
	if _, err := r.ReadAt(buf, ts); err != nil && err != io.EOF {
		return 0, 0, err
	}
	for i := len(buf) - 8; i >= 4; i-- {
		if buf[i] == 'm' && buf[i+1] == 'o' && buf[i+2] == 'o' && buf[i+3] == 'v' {
			cand := ts + int64(i-4)
			size := int64(binary.BigEndian.Uint32(buf[i-4 : i]))
			if size >= 8 && cand+size <= total && cand+size > total-16 {
				return cand, size, nil
			}
		}
	}
	return 0, 0, ErrUnsupported
}

type mp4Child struct {
	typ     string
	payload []byte
}

func mp4Children(b []byte) []mp4Child {
	var out []mp4Child
	for off := 0; off+8 <= len(b); {
		size := int64(binary.BigEndian.Uint32(b[off : off+4]))
		typ := string(b[off+4 : off+8])
		hdr := 8
		if size == 1 {
			if off+16 > len(b) {
				break
			}
			size = int64(binary.BigEndian.Uint64(b[off+8 : off+16]))
			hdr = 16
		} else if size == 0 {
			size = int64(len(b) - off)
		}
		if size < int64(hdr) || off+int(size) > len(b) {
			break
		}
		out = append(out, mp4Child{typ, b[off+hdr : off+int(size)]})
		off += int(size)
	}
	return out
}

func be32(b []byte) uint32 { return binary.BigEndian.Uint32(b) }
func be64(b []byte) uint64 { return binary.BigEndian.Uint64(b) }

type mp4TrackInfo struct {
	width  int
	height int
	pixFmt string
	fps    float64
	durSec float64
}

func parseMoov(data []byte) (*Profile, error) {
	if len(data) < 8 {
		return nil, errBadBox
	}
	kids := mp4Children(data[8:])
	p := &Profile{}
	var mvhdTS, mvhdDur uint64
	maxDur := 0.0
	for _, k := range kids {
		switch k.typ {
		case "mvhd":
			ts, du := parseMvhd(k.payload)
			if ts > 0 {
				mvhdTS, mvhdDur = ts, du
			}
		case "trak":
			st, info, ok := parseTrak(k.payload, len(p.Streams))
			if !ok {
				continue
			}
			p.Streams = append(p.Streams, st)
			if info.durSec > maxDur {
				maxDur = info.durSec
			}
			switch st.Kind {
			case "video":
				if p.VideoCodec == "" {
					p.VideoCodec = st.Codec
					p.Width, p.Height = info.width, info.height
					p.PixelFormat = info.pixFmt
					p.FPS = info.fps
				}
			case "audio":
				if p.AudioCodec == "" {
					p.AudioCodec = st.Codec
				}
			}
		}
	}
	if mvhdTS > 0 && mvhdDur > 0 {
		p.DurationSec = roundSeconds(float64(mvhdDur) / float64(mvhdTS))
	} else {
		p.DurationSec = roundSeconds(maxDur)
	}
	return p, nil
}

func parseMvhd(payload []byte) (uint64, uint64) {
	if len(payload) < 20 {
		return 0, 0
	}
	if payload[0] == 1 {
		if len(payload) < 32 {
			return 0, 0
		}
		d := be64(payload[24:32])
		if d == ^uint64(0) {
			d = 0
		}
		return uint64(be32(payload[20:24])), d
	}
	d := uint64(be32(payload[16:20]))
	if d == 0xFFFFFFFF {
		d = 0
	}
	return uint64(be32(payload[12:16])), d
}

func parseTrak(payload []byte, idx int) (Stream, mp4TrackInfo, bool) {
	var info mp4TrackInfo
	st := Stream{Index: idx}
	var handler string
	var ts, dur uint64
	var lang string
	var minfs [][]byte
	kids := mp4Children(payload)
	for _, k := range kids {
		switch k.typ {
		case "tkhd":
			if len(k.payload) >= 8 {
				w := be32(k.payload[len(k.payload)-8 : len(k.payload)-4])
				h := be32(k.payload[len(k.payload)-4:])
				info.width = int(w >> 16)
				info.height = int(h >> 16)
			}
		case "mdia":
			for _, m := range mp4Children(k.payload) {
				switch m.typ {
				case "mdhd":
					ts, dur, lang = parseMdhd(m.payload)
				case "hdlr":
					if len(m.payload) >= 12 {
						handler = string(m.payload[8:12])
					}
				case "minf":
					minfs = append(minfs, m.payload)
				}
			}
		}
	}
	st.Language = lang
	switch handler {
	case "vide":
		st.Kind = "video"
	case "soun":
		st.Kind = "audio"
	case "subt", "text", "sbtl", "clcp":
		st.Kind = "subtitle"
	default:
		return st, info, false
	}
	for _, minf := range minfs {
		parseMinf(minf, &st, &info, &ts)
	}
	if ts > 0 && dur > 0 {
		info.durSec = float64(dur) / float64(ts)
	}
	return st, info, true
}

func parseMdhd(payload []byte) (uint64, uint64, string) {
	if len(payload) < 20 {
		return 0, 0, ""
	}
	var ts, dur uint64
	var langOff int
	if payload[0] == 1 {
		if len(payload) < 34 {
			return 0, 0, ""
		}
		ts = uint64(be32(payload[20:24]))
		dur = be64(payload[24:32])
		langOff = 32
	} else {
		ts = uint64(be32(payload[12:16]))
		dur = uint64(be32(payload[16:20]))
		langOff = 20
	}
	lang := "und"
	if langOff+2 <= len(payload) {
		code := binary.BigEndian.Uint16(payload[langOff : langOff+2])
		if code >= 0x400 {
			c1 := byte(((code >> 10) & 0x1F) + 0x60)
			c2 := byte(((code >> 5) & 0x1F) + 0x60)
			c3 := byte((code & 0x1F) + 0x60)
			lang = string([]byte{c1, c2, c3})
		}
	}
	return ts, dur, lang
}

func parseMinf(payload []byte, st *Stream, info *mp4TrackInfo, timescale *uint64) {
	for _, k := range mp4Children(payload) {
		if k.typ != "stbl" {
			continue
		}
		var sttsTotalSamples, sttsTotalDelta uint64
		for _, b := range mp4Children(k.payload) {
			switch b.typ {
			case "stsd":
				parseStsd(b.payload, st, info)
			case "stts":
				if len(b.payload) >= 8 {
					n := int(be32(b.payload[4:8]))
					for i := 0; i < n; i++ {
						o := 8 + i*8
						if o+8 > len(b.payload) {
							break
						}
						samples := uint64(be32(b.payload[o : o+4]))
						delta := uint64(be32(b.payload[o+4 : o+8]))
						sttsTotalSamples += samples
						sttsTotalDelta += samples * delta
					}
				}
			}
		}
		if st.Kind == "video" && sttsTotalDelta > 0 && *timescale > 0 && sttsTotalSamples > 0 {
			info.fps = float64(sttsTotalSamples) * float64(*timescale) / float64(sttsTotalDelta)
		}
	}
}

func parseStsd(payload []byte, st *Stream, info *mp4TrackInfo) {
	if len(payload) < 16 {
		return
	}
	entryCount := be32(payload[4:8])
	if entryCount == 0 {
		return
	}
	e := payload[8:]
	size := int(be32(e[0:4]))
	if size < 8 || size > len(e) {
		size = len(e)
	}
	e = e[:size]
	format := string(e[4:8])
	switch st.Kind {
	case "video":
		st.Codec = mp4VideoCodec(format)
		if len(e) >= 36 {
			w := int(binary.BigEndian.Uint16(e[32:34]))
			h := int(binary.BigEndian.Uint16(e[34:36]))
			if w > 0 {
				info.width = w
			}
			if h > 0 {
				info.height = h
			}
		}
		info.pixFmt = mp4PixelFormat(e)
	case "audio":
		st.Codec = mp4AudioCodec(format)
		if len(e) >= 26 {
			st.Channels = int(binary.BigEndian.Uint16(e[24:26]))
		}
	case "subtitle":
		st.Codec = format
	}
}

func mp4VideoCodec(format string) string {
	switch format {
	case "avc1", "avc3":
		return "h264"
	case "hvc1", "hev1":
		return "hevc"
	case "av01":
		return "av1"
	case "vp09":
		return "vp9"
	case "mp4v":
		return "mpeg4"
	}
	return strings.TrimSpace(format)
}

func mp4AudioCodec(format string) string {
	switch format {
	case "mp4a":
		return "aac"
	case "ac-3":
		return "ac3"
	case "ec-3":
		return "eac3"
	case "Opus", "opus":
		return "opus"
	case "fLaC":
		return "flac"
	case "alac":
		return "alac"
	case ".mp3":
		return "mp3"
	}
	return strings.TrimSpace(format)
}

// mp4PixelFormat inspects the codec configuration box inside a visual sample
// entry (hvcC / avcC) for bit depth.
func mp4PixelFormat(entry []byte) string {
	if i := bytes.Index(entry, []byte("hvcC")); i >= 0 && i+4+18 <= len(entry) {
		cfg := entry[i+4:]
		depth := 8 + int(cfg[17]&0x07)
		if depth == 10 {
			return "yuv420p10le"
		}
		return "yuv420p"
	}
	if i := bytes.Index(entry, []byte("avcC")); i >= 0 && i+4+4 <= len(entry) {
		profile := entry[i+5]
		if profile == 110 || profile == 122 || profile == 244 {
			return "yuv420p10le"
		}
		return "yuv420p"
	}
	return ""
}
