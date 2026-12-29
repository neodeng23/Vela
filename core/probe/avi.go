package probe

import (
	"bytes"
	"encoding/binary"
	"io"
)

// AVI: the RIFF avih (Main AVI Header) chunk carries the frame rate and the
// total frame count in the file header, so the duration can be computed from
// the first few kilobytes. OpenDML files leave avih.dwTotalFrames at 0 and
// keep the frame count in the video stream header (strh) instead. ffprobe on
// a truncated remote sample (no idx1 at the end) falls back to how long the
// sampled data lasts.

const aviHeaderScanBytes = 64 << 10

func aviDuration(r io.ReaderAt, size int64) (int64, bool) {
	n := int64(aviHeaderScanBytes)
	if size < n {
		n = size
	}
	if n < 12 {
		return 0, false
	}
	buf := make([]byte, n)
	if _, err := r.ReadAt(buf, 0); err != nil {
		return 0, false
	}
	if !bytes.Equal(buf[0:4], []byte("RIFF")) || !bytes.Equal(buf[8:12], []byte("AVI ")) {
		return 0, false
	}
	// avih payload: dwMicroSecPerFrame (u32), 3 dwords, dwTotalFrames (u32).
	if idx := bytes.Index(buf, []byte("avih")); idx >= 0 && idx+8+20 <= len(buf) {
		if chunkSize := binary.LittleEndian.Uint32(buf[idx+4 : idx+8]); chunkSize >= 20 {
			usPerFrame := binary.LittleEndian.Uint32(buf[idx+8 : idx+12])
			totalFrames := binary.LittleEndian.Uint32(buf[idx+8+16 : idx+8+20])
			if usPerFrame > 0 && totalFrames > 0 {
				if sec := roundSeconds(float64(usPerFrame) * float64(totalFrames) / 1e6); sec > 0 {
					return sec, true
				}
			}
		}
	}
	// OpenDML: video strh with dwScale/dwRate time base and dwLength frames.
	tail := buf
	for off := 0; ; {
		i := bytes.Index(tail, []byte("strh"))
		if i < 0 {
			return 0, false
		}
		idx := off + i
		if idx+8+48 <= len(buf) {
			p := idx + 8
			// fccType 0..4, fccHandler 4..8, dwFlags 8..12, wPriority 12..14,
			// wLanguage 14..16, dwInitialFrames 16..20, dwScale 20..24,
			// dwRate 24..28, dwStart 28..32, dwLength 32..36.
			if bytes.Equal(buf[p:p+4], []byte("vids")) {
				scale := binary.LittleEndian.Uint32(buf[p+20 : p+24])
				rate := binary.LittleEndian.Uint32(buf[p+24 : p+28])
				length := binary.LittleEndian.Uint32(buf[p+32 : p+36])
				if scale > 0 && rate > 0 && length > 0 {
					if sec := roundSeconds(float64(length) * float64(scale) / float64(rate)); sec > 0 {
						return sec, true
					}
				}
			}
		}
		off = idx + 4
		tail = buf[off:]
	}
}
