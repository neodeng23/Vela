// Package media holds Vela's playback decision logic (04-web-playback-hevc.md):
// the server decides how a file should be delivered from the probe profile
// stored on media_file plus the capabilities the client reports.
package media

import "strings"

// Capabilities is what the client reported about itself:
// decode = codec names it can decode ("hevc", "hevc10", "h264", ...),
// maxBitrate (bits/s) and maxWidth (px) are bounds; 0 means no bound.
// Headset marks a VR headset browser (Pico/Quest): its direct-play rule is
// codec-based instead of a flat bitrate/width cap — H.264 8-bit up to 4096
// wide, and HEVC (up to 8192 wide) when the client reports decode support
// for that bit depth. Anything else is transcoded to the headset HLS profile.
// A flat cap forces every 4K VR file through on-demand transcoding, which
// makes each seek wait for a freshly encoded segment.
type Capabilities struct {
	Decode     map[string]bool
	MaxBitrate int64
	MaxWidth   int
	Headset    bool
}

// HeadsetHLSWidth / HeadsetHLSBitrate is the transcode target for headset
// clients that cannot direct-play a file.
const (
	HeadsetHLSWidth   = 1920
	HeadsetHLSBitrate = int64(8_000_000)
	// Headset direct-play width ceilings. H.264 8-bit is the always-on
	// baseline (XR2-class decoders handle 4K60 H.264); HEVC is only direct
	// when the browser claims decode support for its bit depth.
	headsetH264MaxWidth = 4096
	headsetHEVCMaxWidth = 8192
)

// ParseDecode turns the "decode=hevc,hevc10" query value into a codec set.
func ParseDecode(v string) map[string]bool {
	out := map[string]bool{}
	for _, part := range strings.Split(v, ",") {
		if name := strings.ToLower(strings.TrimSpace(part)); name != "" {
			out[name] = true
		}
	}
	return out
}

// Profile is one media file's probe profile (the cached ffprobe facts).
type Profile struct {
	Container        string
	VideoCodec       string
	AudioCodec       string
	PixelFormat      string
	Width            int
	Height           int
	Bitrate          int64 // bits/s; 0 = unknown
	HasBframesNoCtts bool
	DurationSec      int64
	SizeBytes        int64
}

// Plan is the response of GET /api/files/{id}/plan.
type Plan struct {
	Level       int      `json:"level"`
	Protocol    string   `json:"protocol"` // range | hls | transcode
	Src         string   `json:"src,omitempty"`
	FallbackSrc string   `json:"fallbackSrc,omitempty"`
	OriginalSrc string   `json:"originalSrc,omitempty"`
	Segments    []string `json:"segments,omitempty"`
	Processing  bool     `json:"processing"`
	Reason      string   `json:"reason,omitempty"`
	// PlayCheck 是该 media_file 最近一次播放体检的结论（bad 时桌面端自动走分轨兼容）。
	PlayCheck string `json:"playCheck,omitempty"`
}

func (p Profile) tenBit() bool {
	pf := strings.ToLower(p.PixelFormat)
	return strings.Contains(pf, "10") || strings.Contains(pf, "p010") || strings.Contains(pf, "12")
}

func (p Profile) isHEVC() bool {
	switch strings.ToLower(p.VideoCodec) {
	case "hevc", "h265", "hev1", "hvc1":
		return true
	}
	return false
}

func (p Profile) isH264() bool {
	switch strings.ToLower(p.VideoCodec) {
	case "h264", "avc", "avc1":
		return true
	}
	return false
}

// videoDecodable reports whether the browser can decode this video stream.
// HEVC 10-bit needs "hevc10"; plain HEVC (8-bit) is covered by either
// "hevc" or "hevc10". H.264 is direct-playable only in 8-bit.
func (p Profile) videoDecodable(c Capabilities) bool {
	switch {
	case p.isHEVC():
		if p.tenBit() {
			return c.Decode["hevc10"]
		}
		return c.Decode["hevc"] || c.Decode["hevc10"]
	case p.isH264():
		return !p.tenBit()
	case strings.EqualFold(p.VideoCodec, "vp9"):
		return c.Decode["vp9"]
	case strings.EqualFold(p.VideoCodec, "av1"):
		return c.Decode["av1"]
	}
	return false
}

// audioDirectPlayable lists the audio codecs an HTML5 <video> can play in an
// mp4/mkv container without remuxing (04: aac, mp3, no audio).
func (p Profile) audioDirectPlayable() bool {
	switch strings.ToLower(p.AudioCodec) {
	case "", "aac", "mp3":
		return true
	}
	return false
}

func (p Profile) containerDirectPlayable() bool {
	switch strings.ToLower(p.Container) {
	case "mp4", "m4v", "mov", "mkv", "webm":
		return true
	}
	return false
}

func (p Profile) exceeds(c Capabilities) bool {
	if c.Headset {
		return p.headsetExceeds(c)
	}
	if c.MaxBitrate > 0 && p.Bitrate > c.MaxBitrate {
		return true
	}
	if c.MaxWidth > 0 && p.Width > c.MaxWidth {
		return true
	}
	return false
}

// headsetExceeds is the headset direct-play rule: no flat bitrate cap — the
// codec and the client's reported decode support decide.
//   - H.264 8-bit up to 4096 wide: always direct (XR2-class decoders handle
//     4K60 H.264; the bitrate is irrelevant).
//   - HEVC up to 8192 wide: direct only when the browser reports hevc /
//     hevc10 for that bit depth (Emby direct-plays the same way on Pico).
//   - everything else: transcoded to the headset HLS profile.
func (p Profile) headsetExceeds(c Capabilities) bool {
	if p.isH264() {
		return p.tenBit() || p.Width > headsetH264MaxWidth
	}
	if p.isHEVC() {
		if p.tenBit() {
			if !c.Decode["hevc10"] {
				return true
			}
		} else if !c.Decode["hevc"] && !c.Decode["hevc10"] {
			return true
		}
		return p.Width > headsetHEVCMaxWidth
	}
	return true
}

// Decide walks the six-level decision tree (04-web-playback-hevc.md).
// Levels whose streaming machinery arrives with the remux/HLS/transcode step
// are reported as Processing with the protocol the step will serve.
func Decide(p Profile, c Capabilities) Plan {
	exceeded := p.exceeds(c)
	videoOK := p.videoDecodable(c)
	audioOK := p.audioDirectPlayable()
	switch {
	case !exceeded && p.containerDirectPlayable() && videoOK && audioOK && !p.HasBframesNoCtts:
		return Plan{Level: 1, Protocol: "range", Reason: "original playable"}
	case !exceeded && p.isHEVC() && videoOK && !audioOK:
		return Plan{Level: 2, Protocol: "hls", Processing: true, Reason: "HEVC decodable, audio incompatible"}
	case !exceeded && p.HasBframesNoCtts:
		return Plan{Level: 3, Protocol: "hls", Processing: true, Reason: "B-frames without ctts: rebuild header"}
	case !exceeded && p.isH264() && !p.tenBit():
		return Plan{Level: 4, Protocol: "hls", Processing: true, Reason: "H.264 8-bit: HLS"}
	}
	reason := "transcode"
	switch {
	case c.Headset && exceeded:
		reason = "headset: codec/width/decode not direct-playable: transcode"
	case exceeded:
		reason = "exceeds client bitrate/width limit: transcode"
	case !videoOK:
		reason = "video codec not decodable by client: transcode"
	case !p.containerDirectPlayable():
		reason = "container not direct-playable: transcode"
	default:
		reason = "audio/video combination needs transcode"
	}
	return Plan{Level: 5, Protocol: "transcode", Processing: true, Reason: reason}
}

// HLSCaps resolves the transcode bounds a headset client gets when Decide did
// not direct-play: the fixed headset profile (1920 / 8 Mbps). For non-headset
// clients the caller's own maxBitrate/maxWidth pass through unchanged.
func HLSCaps(c Capabilities) (maxWidth int, maxBitrate int64) {
	if c.Headset {
		return HeadsetHLSWidth, HeadsetHLSBitrate
	}
	return c.MaxWidth, c.MaxBitrate
}
