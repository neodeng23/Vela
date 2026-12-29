package probe

import (
	"bytes"
	"encoding/binary"
	"io"
)

// Ogg has no duration field either: the last page of the audio stream (Vorbis
// or Opus) carries the total granule position (sample count) in its header.
// ffprobe on a truncated remote sample reports only what the sample covers.
// Ogg-encapsulated video files (OGM: video + Vorbis) are handled through the
// Vorbis audio stream the same way.

const (
	oggScanHeadBytes = 256 << 10
	oggScanTailBytes = 512 << 10
	oggPageHeader    = 27
)

// oggAudioStream walks the pages at the start of buf and returns the serial
// and sample rate of the first Vorbis (or Opus) stream.
func oggAudioStream(buf []byte) (serial uint32, rate int64, ok bool) {
	for off := 0; off+oggPageHeader <= len(buf); {
		if !bytes.Equal(buf[off:off+4], []byte("OggS")) || buf[off+4] != 0 {
			return 0, 0, false
		}
		ser := binary.LittleEndian.Uint32(buf[off+14 : off+18])
		nsegs := int(buf[off+26])
		pstart := off + oggPageHeader + nsegs
		if pstart > len(buf) {
			return 0, 0, false
		}
		plen := 0
		for _, s := range buf[off+oggPageHeader : pstart] {
			plen += int(s)
		}
		if pstart+plen > len(buf) {
			return 0, 0, false
		}
		payload := buf[pstart : pstart+plen]
		if len(payload) >= 16 && bytes.HasPrefix(payload, []byte("\x01vorbis")) {
			return ser, int64(binary.LittleEndian.Uint32(payload[12:16])), true
		}
		if len(payload) >= 19 && bytes.HasPrefix(payload, []byte("OpusHead")) {
			return ser, 48000, true
		}
		off = pstart + plen
	}
	return 0, 0, false
}

// oggDuration returns the duration of an Ogg file from the last granule
// position of its audio stream.
func oggDuration(r io.ReaderAt, size int64) (int64, bool) {
	if size <= 0 {
		return 0, false
	}
	hn := int64(oggScanHeadBytes)
	if size < hn {
		hn = size
	}
	head, ok := readAtRegion(r, 0, hn)
	if !ok {
		return 0, false
	}
	serial, rate, ok := oggAudioStream(head)
	if !ok || rate <= 0 {
		return 0, false
	}
	tn := int64(oggScanTailBytes)
	toff := size - tn
	if toff < 0 {
		toff = 0
	}
	tail, ok := readAtRegion(r, toff, size-toff)
	if !ok {
		return 0, false
	}
	var maxGran int64 = -1
	for i := 0; i+oggPageHeader <= len(tail); {
		j := bytes.Index(tail[i:], []byte("OggS"))
		if j < 0 {
			break
		}
		off := i + j
		i = off + 4
		if tail[off+4] != 0 {
			continue
		}
		if binary.LittleEndian.Uint32(tail[off+14:off+18]) != serial {
			continue
		}
		g := int64(binary.LittleEndian.Uint64(tail[off+6 : off+14]))
		if g >= 0 && g > maxGran {
			maxGran = g
		}
	}
	if maxGran <= 0 {
		return 0, false
	}
	sec := roundSeconds(float64(maxGran) / float64(rate))
	if sec <= 0 {
		return 0, false
	}
	return sec, true
}
