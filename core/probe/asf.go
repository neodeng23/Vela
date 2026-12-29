package probe

import (
	"bytes"
	"encoding/binary"
	"io"
)

// ASF/WMV: the real duration lives in the File Properties Object of the ASF
// header, which sits at the very start of the file. ffprobe on a truncated
// remote sample (see probeFFprobe) reports how long the sampled packets last
// instead (a few seconds), so the header is read in process.

var (
	asfHeaderGUID = [16]byte{
		0x30, 0x26, 0xB2, 0x75, 0x8E, 0x66, 0xCF, 0x11,
		0xA6, 0xD9, 0x00, 0xAA, 0x00, 0x62, 0xCE, 0x6C,
	}
	asfFilePropsGUID = [16]byte{
		0xA1, 0xDC, 0xAB, 0x8C, 0x47, 0xA9, 0xCF, 0x11,
		0x8E, 0xE4, 0x00, 0xC0, 0x0C, 0x20, 0x53, 0x65,
	}
)

const asfMaxHeaderBytes = 1 << 20

// asfDuration reads the play duration from the ASF header (File Properties
// Object). Returns ok=false when the header is not ASF, the duration is not
// recorded (live/broadcast captures), or the file is too short.
func asfDuration(r io.ReaderAt, size int64) (int64, bool) {
	var head [30]byte
	if size < 30 {
		return 0, false
	}
	if _, err := r.ReadAt(head[:], 0); err != nil {
		return 0, false
	}
	if !bytes.Equal(head[:16], asfHeaderGUID[:]) {
		return 0, false
	}
	headerSize := int64(binary.LittleEndian.Uint64(head[16:24]))
	if headerSize < 30 || headerSize > asfMaxHeaderBytes || headerSize > size {
		return 0, false
	}
	buf := make([]byte, headerSize)
	if _, err := r.ReadAt(buf, 0); err != nil {
		return 0, false
	}
	for off := int64(30); off+24 <= headerSize; {
		objSize := int64(binary.LittleEndian.Uint64(buf[off+16 : off+24]))
		if objSize < 24 || off+objSize > headerSize {
			break
		}
		if bytes.Equal(buf[off:off+16], asfFilePropsGUID[:]) && objSize >= 24+80 {
			p := off + 24
			playDur := binary.LittleEndian.Uint64(buf[p+40 : p+48]) // 100 ns units
			preroll := binary.LittleEndian.Uint64(buf[p+56 : p+64]) // milliseconds
			flags := binary.LittleEndian.Uint32(buf[p+64 : p+68])
			if flags&0x01 != 0 || playDur == 0 { // broadcast: duration is unknown
				return 0, false
			}
			sec := roundSeconds(float64(playDur)/1e7 - float64(preroll)/1000)
			if sec <= 0 {
				return 0, false
			}
			return sec, true
		}
		// The object size includes its own 24-byte header.
		off += objSize
	}
	return 0, false
}
