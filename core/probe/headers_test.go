package probe

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// makeASFHeader builds a minimal ASF header object holding one File
// Properties Object (same layout as a real .wmv header).
func makeASFHeader(playDur100ns, prerollMs uint64, flags uint32) []byte {
	const filePropsSize = 80
	payload := make([]byte, filePropsSize)
	binary.LittleEndian.PutUint64(payload[40:48], playDur100ns)
	binary.LittleEndian.PutUint64(payload[56:64], prerollMs)
	binary.LittleEndian.PutUint32(payload[64:68], flags)
	obj := make([]byte, 0, 24+filePropsSize)
	obj = append(obj, asfFilePropsGUID[:]...)
	var sz [8]byte
	binary.LittleEndian.PutUint64(sz[:], uint64(24+filePropsSize))
	obj = append(obj, sz[:]...)
	obj = append(obj, payload...)
	headerSize := uint64(30 + len(obj))
	out := make([]byte, 0, headerSize)
	out = append(out, asfHeaderGUID[:]...)
	binary.LittleEndian.PutUint64(sz[:], headerSize)
	out = append(out, sz[:]...)
	out = append(out, 1, 0, 0, 0) // object count
	out = append(out, 1, 2)       // reserved
	out = append(out, obj...)
	return out
}

func TestASFDurationFromHeader(t *testing.T) {
	// 300s play duration, 5s preroll → 295s
	buf := makeASFHeader(300*1e7, 5000, 0)
	d, ok := asfDuration(bytes.NewReader(buf), int64(len(buf)))
	if !ok || d != 295 {
		t.Fatalf("asfDuration = %d ok=%v (want 295)", d, ok)
	}
	// broadcast flag: duration unknown
	buf = makeASFHeader(300*1e7, 5000, 1)
	if _, ok := asfDuration(bytes.NewReader(buf), int64(len(buf))); ok {
		t.Fatal("broadcast ASF must not report a duration")
	}
	// not an ASF file
	if _, ok := asfDuration(bytes.NewReader([]byte("not an asf file...........")), 27); ok {
		t.Fatal("garbage must not report a duration")
	}
}

func TestAVIDurationFromHeader(t *testing.T) {
	// RIFF AVI with a LIST hdrl holding one avih chunk.
	avih := make([]byte, 56)
	binary.LittleEndian.PutUint32(avih[0:4], 33367)   // µs per frame
	binary.LittleEndian.PutUint32(avih[16:20], 66339) // total frames → 2213.5s
	chunk := append([]byte("avih"), make([]byte, 4)...)
	binary.LittleEndian.PutUint32(chunk[4:8], 56)
	chunk = append(chunk, avih...)
	hdrl := append([]byte("LIST"), make([]byte, 4)...)
	binary.LittleEndian.PutUint32(hdrl[4:8], uint32(4+len(chunk)))
	hdrl = append(hdrl, []byte("hdrl")...)
	hdrl = append(hdrl, chunk...)
	out := append([]byte("RIFF"), make([]byte, 4)...)
	out = append(out, []byte("AVI ")...)
	out = append(out, hdrl...)
	d, ok := aviDuration(bytes.NewReader(out), int64(len(out)))
	if !ok || d != 2214 {
		t.Fatalf("aviDuration = %d ok=%v (want 2214)", d, ok)
	}
	// zero total frames (OpenDML): cannot tell
	avih2 := make([]byte, 56)
	binary.LittleEndian.PutUint32(avih2[0:4], 33367)
	chunk2 := append([]byte("avih"), make([]byte, 4)...)
	binary.LittleEndian.PutUint32(chunk2[4:8], 56)
	chunk2 = append(chunk2, avih2...)
	out2 := append([]byte("RIFF"), make([]byte, 4)...)
	out2 = append(out2, []byte("AVI ")...)
	out2 = append(out2, chunk2...)
	if _, ok := aviDuration(bytes.NewReader(out2), int64(len(out2))); ok {
		t.Fatal("AVI without total frames must not report a duration")
	}
}
