// Package media holds Vela's playback decision logic (04-web-playback-hevc.md):
// the server decides how a file should be delivered from the probe profile
// stored on media_file plus the capabilities the client reports.
package media

import "strings"

// Capabilities is what the client reported about itself:
// decode = codec names it can decode ("hevc", "hevc10", "h264", ...),
// maxBitrate (bits/s) and maxWidth (px) are bounds; 0 means no bound.
type Capabilities struct {
	Decode     map[string]bool
	MaxBitrate int64
	MaxWidth   int
}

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
	if c.MaxBitrate > 0 && p.Bitrate > c.MaxBitrate {
		return true
	}
	if c.MaxWidth > 0 && p.Width > c.MaxWidth {
		return true
	}
	return false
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
		return Plan{Level: 2, Protocol: "hls", Processing: true, Reason: "HEVC decodable, audio incompatible: remux to fMP4"}
	case !exceeded && p.HasBframesNoCtts:
		return Plan{Level: 3, Protocol: "hls", Processing: true, Reason: "B-frames without ctts: rebuild header"}
	case !exceeded && p.isH264() && !p.tenBit():
		return Plan{Level: 4, Protocol: "hls", Processing: true, Reason: "H.264 8-bit: HLS copy"}
	}
	reason := "transcode"
	switch {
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
