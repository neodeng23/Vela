package probe

import (
	"encoding/binary"
	"io"
	"math"
	"path"
	"strings"
)

// EBML element ids.
const (
	idEBML            = 0x1A45DFA3
	idSegment         = 0x18538067
	idSeekHead        = 0x114D9B74
	idInfo            = 0x1549A966
	idTimecodeScale   = 0x2AD7B1
	idDuration        = 0x4489
	idTracks          = 0x1654AE6B
	idTrackEntry      = 0xAE
	idTrackNumber     = 0xD7
	idTrackType       = 0x83
	idCodecID         = 0x86
	idCodecPrivate    = 0x63A2
	idLanguage        = 0x22B59C
	idName            = 0x536E
	idFlagDefault     = 0x88
	idFlagForced      = 0x55AA
	idDefaultDuration = 0x23E383
	idVideo           = 0xE0
	idPixelWidth      = 0xB0
	idPixelHeight     = 0xBA
	idAudio           = 0xE1
	idChannels        = 0x9F
	idCluster         = 0x1F43B675
	idCues            = 0x1C53BB6B
)

func vintID(b []byte) (id uint32, n int, ok bool) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0, false
	}
	first := b[0]
	n = 1
	mask := byte(0x80)
	for n <= 4 && first&mask == 0 {
		mask >>= 1
		n++
	}
	if n > 4 || n > len(b) {
		return 0, 0, false
	}
	var v uint32
	for i := 0; i < n; i++ {
		v = v<<8 | uint32(b[i])
	}
	return v, n, true
}

func vintSize(b []byte) (size uint64, n int, unknown bool, ok bool) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0, false, false
	}
	first := b[0]
	n = 1
	mask := byte(0x80)
	for first&mask == 0 {
		mask >>= 1
		n++
		if n > 8 {
			return 0, 0, false, false
		}
	}
	if n > len(b) {
		return 0, 0, false, false
	}
	size = uint64(first & (mask - 1))
	for i := 1; i < n; i++ {
		size = size<<8 | uint64(b[i])
	}
	if size == (uint64(1)<<(7*uint(n)))-1 {
		unknown = true
	}
	return size, n, unknown, true
}

// ebmlElements iterates the children of an EBML container. fn returns false
// to stop iteration. An unknown-size element is passed the remaining bytes.
func ebmlElements(b []byte, fn func(id uint32, data []byte, unknown bool) bool) {
	off := 0
	for off < len(b) {
		id, n1, ok := vintID(b[off:])
		if !ok {
			return
		}
		sz, n2, unk, ok := vintSize(b[off+n1:])
		if !ok {
			return
		}
		hdr := n1 + n2
		if unk || sz > uint64(len(b)-off-hdr) {
			fn(id, b[off+hdr:], true)
			return
		}
		end := off + hdr + int(sz)
		if !fn(id, b[off+hdr:end], false) {
			return
		}
		off = end
	}
}

func ebmlUint(b []byte) (uint64, bool) {
	if len(b) == 0 || len(b) > 8 {
		return 0, false
	}
	var v uint64
	for _, c := range b {
		v = v<<8 | uint64(c)
	}
	return v, true
}

func ebmlFloat(b []byte) (float64, bool) {
	switch len(b) {
	case 4:
		return float64(math.Float32frombits(binary.BigEndian.Uint32(b))), true
	case 8:
		return math.Float64frombits(binary.BigEndian.Uint64(b)), true
	}
	return 0, false
}

type mkvExtra struct {
	width  int
	height int
	pixFmt string
	fps    float64
}

func parseTrackEntry(data []byte, idx int) (Stream, mkvExtra, bool) {
	st := Stream{Index: idx}
	var ex mkvExtra
	var trackType uint64
	var codecID string
	var codecPrivate []byte
	var defDuration uint64
	ebmlElements(data, func(id uint32, d []byte, _ bool) bool {
		switch id {
		case idTrackType:
			trackType, _ = ebmlUint(d)
		case idCodecID:
			codecID = string(d)
		case idCodecPrivate:
			codecPrivate = d
		case idLanguage:
			st.Language = string(d)
		case idName:
			st.Title = string(d)
		case idFlagDefault:
			if v, ok := ebmlUint(d); ok {
				st.Default = v != 0
			}
		case idFlagForced:
			if v, ok := ebmlUint(d); ok {
				st.Forced = v != 0
			}
		case idDefaultDuration:
			defDuration, _ = ebmlUint(d)
		case idVideo:
			ebmlElements(d, func(vid uint32, vd []byte, _ bool) bool {
				switch vid {
				case idPixelWidth:
					if v, ok := ebmlUint(vd); ok {
						ex.width = int(v)
					}
				case idPixelHeight:
					if v, ok := ebmlUint(vd); ok {
						ex.height = int(v)
					}
				}
				return true
			})
		case idAudio:
			ebmlElements(d, func(aid uint32, ad []byte, _ bool) bool {
				if aid == idChannels {
					if v, ok := ebmlUint(ad); ok {
						st.Channels = int(v)
					}
				}
				return true
			})
		}
		return true
	})
	switch trackType {
	case 1:
		st.Kind = "video"
	case 2:
		st.Kind = "audio"
	case 17:
		st.Kind = "subtitle"
	default:
		return st, ex, false
	}
	st.Codec = mkvCodec(codecID)
	if st.Kind == "video" {
		if defDuration > 0 {
			ex.fps = 1e9 / float64(defDuration)
		}
		ex.pixFmt = mkvPixelFormat(st.Codec, codecPrivate)
	}
	return st, ex, true
}

func probeMKV(src Source) (*Profile, error) {
	if src.R == nil || src.Size < 4 {
		return nil, ErrUnsupported
	}
	win := int64(2 << 20)
	if src.Size < win {
		win = src.Size
	}
	buf := make([]byte, win)
	if _, err := src.R.ReadAt(buf, 0); err != nil && err != io.EOF {
		return nil, err
	}
	p := &Profile{Container: containerName(strings.ToLower(path.Ext(src.Name)))}

	var scale uint64 = 1_000_000
	var durUnits float64
	var streams []Stream
	var haveInfo, haveTracks bool

	ebmlElements(buf, func(id uint32, data []byte, _ bool) bool {
		switch id {
		case idEBML, idSeekHead, idCues:
			return true
		case idSegment:
			ebmlElements(data, func(cid uint32, cdata []byte, cunk bool) bool {
				switch cid {
				case idInfo:
					haveInfo = true
					ebmlElements(cdata, func(iid uint32, idata []byte, _ bool) bool {
						switch iid {
						case idTimecodeScale:
							if v, ok := ebmlUint(idata); ok {
								scale = v
							}
						case idDuration:
							if v, ok := ebmlFloat(idata); ok {
								durUnits = v
							}
						}
						return true
					})
				case idTracks:
					haveTracks = true
					ebmlElements(cdata, func(tid uint32, tdata []byte, _ bool) bool {
						if tid == idTrackEntry {
							st, ex, ok := parseTrackEntry(tdata, len(streams))
							if !ok {
								return true
							}
							streams = append(streams, st)
							switch st.Kind {
							case "video":
								if p.VideoCodec == "" {
									p.VideoCodec = st.Codec
									p.Width, p.Height = ex.width, ex.height
									p.PixelFormat = ex.pixFmt
									p.FPS = ex.fps
								}
							case "audio":
								if p.AudioCodec == "" {
									p.AudioCodec = st.Codec
								}
							}
						}
						return true
					})
				case idCluster, idCues:
					return false
				default:
					if cunk {
						return false
					}
				}
				return true
			})
		}
		return true
	})
	if !haveInfo && !haveTracks {
		return nil, ErrUnsupported
	}
	p.Streams = streams
	if durUnits > 0 {
		p.DurationSec = roundSeconds(durUnits * float64(scale) / 1e9)
	}
	p.Bitrate = guessBitrate(src.Size, p.DurationSec)
	return p, nil
}

func mkvCodec(codecID string) string {
	switch {
	case codecID == "V_MPEG4/ISO/AVC":
		return "h264"
	case codecID == "V_MPEGH/ISO/HEVC":
		return "hevc"
	case codecID == "V_AV1":
		return "av1"
	case codecID == "V_VP9":
		return "vp9"
	case codecID == "V_VP8":
		return "vp8"
	case codecID == "V_MPEG2":
		return "mpeg2video"
	case strings.HasPrefix(codecID, "V_MPEG4/ISO"):
		return "mpeg4"
	case strings.HasPrefix(codecID, "A_AAC"):
		return "aac"
	case codecID == "A_AC3":
		return "ac3"
	case codecID == "A_EAC3":
		return "eac3"
	case codecID == "A_DTS":
		return "dts"
	case codecID == "A_TRUEHD":
		return "truehd"
	case codecID == "A_FLAC":
		return "flac"
	case codecID == "A_OPUS":
		return "opus"
	case codecID == "A_VORBIS":
		return "vorbis"
	case codecID == "A_MPEG/L3":
		return "mp3"
	case codecID == "S_TEXT/UTF8":
		return "subrip"
	case codecID == "S_TEXT/ASS", codecID == "S_TEXT/SSA":
		return "ass"
	case codecID == "S_TEXT/WEBVTT":
		return "webvtt"
	case codecID == "S_HDMV/PGS":
		return "hdmv_pgs_subtitle"
	case codecID == "S_VOBSUB":
		return "dvd_subtitle"
	}
	return strings.ToLower(codecID)
}

func mkvPixelFormat(codec string, private []byte) string {
	switch codec {
	case "hevc":
		if len(private) >= 18 {
			if 8+int(private[17]&0x07) == 10 {
				return "yuv420p10le"
			}
			return "yuv420p"
		}
	case "h264":
		if len(private) >= 2 {
			if p := private[1]; p == 110 || p == 122 || p == 244 {
				return "yuv420p10le"
			}
			return "yuv420p"
		}
	case "av1":
		if len(private) >= 3 && private[2]&0x40 != 0 {
			return "yuv420p10le"
		}
	}
	return ""
}
