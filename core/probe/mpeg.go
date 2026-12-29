package probe

import (
	"bytes"
	"io"
)

// MPEG-PS / MPEG-TS carry no duration field in any header: the length is the
// span between the first and the last PES presentation timestamp (90 kHz).
// ffprobe on a truncated remote sample (see probeFFprobe) only sees the
// sampled packets and reports a few seconds, so the first and last PTS are
// read from the head and the tail of the file instead. Both MPEG-1 and MPEG-2
// PES header syntax appear in the wild.

const (
	pesScanHeadBytes = 256 << 10
	pesScanTailBytes = 512 << 10
	ptsClock         = 90000
	ptsMod           = int64(1) << 33
)

// decodePTS decodes a 5-byte PES PTS field.
func decodePTS(b []byte) (int64, bool) {
	if b[0]&1 != 1 || b[2]&1 != 1 || b[4]&1 != 1 { // marker bits
		return 0, false
	}
	pts := int64((b[0]>>1)&7)<<30 | int64(b[1])<<22 | int64(b[2]>>1)<<15 | int64(b[3])<<7 | int64(b[4]>>1)
	return pts, true
}

// pesTimestamps returns the first PTS encountered in buf and the largest PTS
// value seen in it (stream ids 0xC0-0xEF: video 0xE0-0xEF, audio 0xC0-0xDF).
func pesTimestamps(buf []byte) (first, last int64, ok bool) {
	for i := 0; i+4 <= len(buf); {
		j := bytes.Index(buf[i:], []byte{0, 0, 1})
		if j < 0 {
			break
		}
		j += i
		i = j + 3
		sid := buf[j+3]
		if sid < 0xC0 || sid > 0xEF {
			continue
		}
		pts := int64(-1)
		// MPEG-1 PES: PTS (0010 prefix) or PTS+DTS (0011) right after the
		// length, or behind a 2-byte STD buffer header (e.g. 0x60 0x2e).
		for _, p := range [2]int{j + 6, j + 8} {
			if p+5 > len(buf) {
				continue
			}
			if b := buf[p]; b&0xF0 == 0x20 || b&0xF0 == 0x30 {
				if v, ok := decodePTS(buf[p : p+5]); ok {
					pts = v
					break
				}
			}
		}
		// MPEG-2 PES: flags byte 0x80.. then PTS at +3.
		if pts < 0 && j+14 <= len(buf) && buf[j+6]&0xC0 == 0x80 && buf[j+7]&0x80 != 0 {
			if v, ok := decodePTS(buf[j+9 : j+14]); ok {
				pts = v
			}
		}
		if pts < 0 {
			continue
		}
		if !ok {
			first, last, ok = pts, pts, true
			continue
		}
		if pts > last {
			last = pts
		}
	}
	return first, last, ok
}

func readAtRegion(r io.ReaderAt, off, n int64) ([]byte, bool) {
	if off < 0 || n <= 0 {
		return nil, false
	}
	buf := make([]byte, n)
	got, err := r.ReadAt(buf, off)
	if got < len(buf) && err != nil {
		return nil, false
	}
	return buf, true
}

// mpegPESDuration returns the duration of an MPEG-PS / MPEG-TS file from the
// first and last PES timestamps.
func mpegPESDuration(r io.ReaderAt, size int64) (int64, bool) {
	if size <= 0 {
		return 0, false
	}
	hn := int64(pesScanHeadBytes)
	if size < hn {
		hn = size
	}
	head, ok := readAtRegion(r, 0, hn)
	if !ok {
		return 0, false
	}
	first, _, ok := pesTimestamps(head)
	if !ok {
		return 0, false
	}
	tn := int64(pesScanTailBytes)
	toff := size - tn
	if toff < 0 {
		toff = 0
	}
	tail, ok := readAtRegion(r, toff, size-toff)
	if !ok {
		return 0, false
	}
	_, last, ok := pesTimestamps(tail)
	if !ok {
		return 0, false
	}
	diff := (last - first + ptsMod) % ptsMod
	if diff <= 0 {
		return 0, false
	}
	sec := roundSeconds(float64(diff) / ptsClock)
	if sec <= 0 {
		return 0, false
	}
	return sec, true
}
