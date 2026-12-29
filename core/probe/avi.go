package probe

import (
	"bytes"
	"encoding/binary"
	"io"
)

// AVI: the RIFF avih (Main AVI Header) chunk carries the frame rate and the
// total frame count in the file header, so the duration can be computed from
// the first few kilobytes. ffprobe on a truncated remote sample (no idx1 at
// the end) falls back to how long the sampled data lasts.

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
	idx := bytes.Index(buf, []byte("avih"))
	if idx < 0 || idx+4+4+20 > len(buf) {
		return 0, false
	}
	chunkSize := binary.LittleEndian.Uint32(buf[idx+4 : idx+8])
	if chunkSize < 20 {
		return 0, false
	}
	usPerFrame := binary.LittleEndian.Uint32(buf[idx+8 : idx+12])
	totalFrames := binary.LittleEndian.Uint32(buf[idx+8+16 : idx+8+20])
	if usPerFrame == 0 || totalFrames == 0 {
		return 0, false
	}
	sec := roundSeconds(float64(usPerFrame) * float64(totalFrames) / 1e6)
	if sec <= 0 {
		return 0, false
	}
	return sec, true
}
