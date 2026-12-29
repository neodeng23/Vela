package probe

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func encPTS(pts int64) []byte {
	b := make([]byte, 5)
	b[0] = 0x21 | byte(((pts>>30)&7)<<1)
	b[1] = byte(pts >> 22)
	b[2] = byte(((pts>>15)&0x7f)<<1) | 1
	b[3] = byte(pts >> 7)
	b[4] = byte((pts&0x7f)<<1) | 1
	return b
}

// pesMPEG2 builds one byte stream of an MPEG-2 PES packet header with PTS.
func pesMPEG2(pts int64) []byte {
	out := []byte{0, 0, 1, 0xE0, 0x00, 0x00, 0x80, 0x80, 0x05}
	return append(out, encPTS(pts)...)
}

// pesMPEG1 builds one byte stream of an MPEG-1 PES packet header (PTS only).
func pesMPEG1(pts int64) []byte {
	out := []byte{0, 0, 1, 0xE0, 0x00, 0x00}
	p := encPTS(pts)
	p[0] = (p[0] &^ 0xF0) | 0x20
	return append(out, p...)
}

func TestPESTimestamps(t *testing.T) {
	// MPEG-2 PES
	buf := append(pesMPEG2(90000), pesMPEG2(180000)...)
	first, last, ok := pesTimestamps(buf)
	if !ok || first != 90000 || last != 180000 {
		t.Fatalf("mpeg2: %d %d %v", first, last, ok)
	}
	// MPEG-1 PES
	first, last, ok = pesTimestamps(pesMPEG1(48003))
	if !ok || first != 48003 || last != 48003 {
		t.Fatalf("mpeg1: %d %d %v", first, last, ok)
	}
	// garbage without valid marker bits is rejected
	bad := []byte{0, 0, 1, 0xE0, 0, 0, 0x80, 0x80, 5, 0x20, 0, 0, 0, 0}
	if _, _, ok := pesTimestamps(bad); ok {
		t.Fatal("garbage PES must not parse")
	}
}

func TestPESTimestampsMPEG1STDHeader(t *testing.T) {
	// MPEG-1 PES carries a 2-byte STD buffer header (0x60 0x2e) before the
	// PTS prefix in some encoders.
	p := encPTS(14201)
	q := append([]byte{0x60, 0x2e}, p...)
	q = append(q, encPTS(12000)...)
	buf := append([]byte{0, 0, 1, 0xE0, 0x08, 0xf0}, q...)
	first, last, ok := pesTimestamps(buf)
	if !ok || first != 14201 || last != 14201 {
		t.Fatalf("std header: %d %d %v", first, last, ok)
	}
}

func TestMPEGPESDuration(t *testing.T) {
	// 2 MiB fake file: MPEG-1 head PTS 1s, MPEG-2 tail PTS 1s+600s.
	const size = 2 << 20
	f := make([]byte, size)
	copy(f, pesMPEG1(90000))
	tail := pesMPEG2(90000 + 600*90000)
	copy(f[size-len(tail):], tail)
	d, ok := mpegPESDuration(bytes.NewReader(f), size)
	if !ok || d != 600 {
		t.Fatalf("mpegPESDuration = %d ok=%v (want 600)", d, ok)
	}
}

func oggPage(serial uint32, granule int64, payload []byte) []byte {
	p := make([]byte, 0, oggPageHeader+1+len(payload))
	p = append(p, []byte("OggS")...)
	p = append(p, 0, 2) // version, header type
	var g [8]byte
	binary.LittleEndian.PutUint64(g[:], uint64(granule))
	p = append(p, g[:]...)
	var s [4]byte
	binary.LittleEndian.PutUint32(s[:], serial)
	p = append(p, s[:]...)
	p = append(p, 0, 0, 0, 0, 0, 0, 0, 0) // sequence, crc
	p = append(p, 1, byte(len(payload)))
	p = append(p, payload...)
	return p
}

func TestOGGDuration(t *testing.T) {
	// Vorbis identification header page (serial 7, 48 kHz) + tail page with
	// granule 48000*900 → 900s.
	vh := make([]byte, 16)
	copy(vh, "\x01vorbis")
	binary.LittleEndian.PutUint32(vh[12:16], 48000)
	head := oggPage(7, 0, vh)
	tail := oggPage(7, 48000*900, make([]byte, 100))
	// other serial page in the tail must be ignored
	other := oggPage(9, 123456789, make([]byte, 10))
	f := make([]byte, 1<<20)
	copy(f, head)
	copy(f[len(f)-len(tail)-len(other):], other)
	copy(f[len(f)-len(tail):], tail)
	d, ok := oggDuration(bytes.NewReader(f), int64(len(f)))
	if !ok || d != 900 {
		t.Fatalf("oggDuration = %d ok=%v (want 900)", d, ok)
	}
}
