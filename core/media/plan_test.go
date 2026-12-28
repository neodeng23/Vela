package media

import "testing"

func TestDecideDirectPlay(t *testing.T) {
	p := Profile{Container: "mp4", VideoCodec: "h264", AudioCodec: "aac", PixelFormat: "yuv420p", Width: 1920, Bitrate: 4_000_000}
	cap := Capabilities{Decode: ParseDecode("hevc,hevc10"), MaxBitrate: 8_000_000, MaxWidth: 1920}
	if plan := Decide(p, cap); plan.Level != 1 || plan.Protocol != "range" || plan.Processing {
		t.Fatalf("h264+aac mp4 = %+v", plan)
	}
	// mkv with h264/aac is also direct playable
	p.Container = "mkv"
	if plan := Decide(p, cap); plan.Level != 1 || plan.Protocol != "range" {
		t.Fatalf("h264+aac mkv = %+v", plan)
	}
	// no audio is fine too
	p.AudioCodec = ""
	if plan := Decide(p, cap); plan.Level != 1 {
		t.Fatalf("no audio = %+v", plan)
	}
}

func TestDecideHEVC(t *testing.T) {
	p := Profile{Container: "mp4", VideoCodec: "hevc", AudioCodec: "aac", PixelFormat: "yuv420p10le", Width: 3840, Bitrate: 12_000_000}
	// 10-bit HEVC only decodable when the client reports hevc10
	no10 := Capabilities{Decode: ParseDecode("hevc")}
	if plan := Decide(p, no10); plan.Level != 5 || plan.Protocol != "transcode" {
		t.Fatalf("10bit hevc without hevc10 = %+v", plan)
	}
	with10 := Capabilities{Decode: ParseDecode("hevc,hevc10")}
	if plan := Decide(p, with10); plan.Level != 1 || plan.Protocol != "range" {
		t.Fatalf("10bit hevc with hevc10 = %+v", plan)
	}
	// 8-bit HEVC decodable with plain hevc
	p.PixelFormat = "yuv420p"
	if plan := Decide(p, capNo10()); plan.Level != 1 {
		t.Fatalf("8bit hevc with hevc = %+v", plan)
	}
	// HEVC decodable but incompatible audio (dts) -> level 2 remux
	p.AudioCodec = "dts"
	if plan := Decide(p, with10); plan.Level != 2 || plan.Protocol != "hls" || !plan.Processing {
		t.Fatalf("hevc + dts = %+v", plan)
	}
	// HEVC decodable but audio incompatible AND bitrate exceeded -> transcode
	if plan := Decide(p, Capabilities{Decode: ParseDecode("hevc,hevc10"), MaxBitrate: 8_000_000}); plan.Level != 5 {
		t.Fatalf("hevc + dts over bitrate = %+v", plan)
	}
}

func capNo10() Capabilities { return Capabilities{Decode: ParseDecode("hevc")} }

func TestDecideOtherLevels(t *testing.T) {
	// B-frames without ctts -> level 3 rebuild header
	p := Profile{Container: "mp4", VideoCodec: "h264", AudioCodec: "aac", Width: 1280, Bitrate: 2_000_000, HasBframesNoCtts: true}
	if plan := Decide(p, Capabilities{}); plan.Level != 3 {
		t.Fatalf("ctts defect = %+v", plan)
	}
	// H.264 8-bit with incompatible audio -> level 4 HLS copy
	p = Profile{Container: "mkv", VideoCodec: "h264", AudioCodec: "ac3", Width: 1280, Bitrate: 2_000_000}
	if plan := Decide(p, Capabilities{}); plan.Level != 4 || plan.Protocol != "hls" {
		t.Fatalf("h264 + ac3 = %+v", plan)
	}
	// H.264 8-bit exceeding maxWidth -> level 5 transcode
	if plan := Decide(p, Capabilities{MaxWidth: 640}); plan.Level != 5 || plan.Protocol != "transcode" {
		t.Fatalf("h264 over width = %+v", plan)
	}
	// ts container with h264 8-bit: HLS copy (level 4) works regardless of container
	p = Profile{Container: "ts", VideoCodec: "h264", AudioCodec: "aac"}
	if plan := Decide(p, Capabilities{}); plan.Level != 4 {
		t.Fatalf("ts = %+v", plan)
	}
	// 10-bit h264 -> not direct playable, level 5
	p = Profile{Container: "mp4", VideoCodec: "h264", AudioCodec: "aac", PixelFormat: "yuv420p10le"}
	if plan := Decide(p, Capabilities{}); plan.Level != 5 {
		t.Fatalf("10bit h264 = %+v", plan)
	}
}

func TestDecideHeadset(t *testing.T) {
	// Headset profile: H.264 8-bit up to 4096 wide direct-plays regardless
	// of bitrate (4K VR at ~27 Mbps is the common case); no flat 8M/1920 cap.
	hs := Capabilities{Headset: true}
	vr := Profile{Container: "mp4", VideoCodec: "h264", AudioCodec: "aac", PixelFormat: "yuv420p", Width: 4096, Height: 2048, Bitrate: 27_000_000}
	if plan := Decide(vr, hs); plan.Level != 1 || plan.Protocol != "range" {
		t.Fatalf("headset 4K h264 8bit = %+v", plan)
	}
	// Width is measured on the encoded frame: a portrait 2880x5760 is wider
	// than 4096 on its long edge too, but p.Width is the coded width (2880)
	// so it direct-plays; a 5760x2880 landscape frame does not.
	vr.Width, vr.Height = 5760, 2880
	if plan := Decide(vr, hs); plan.Level != 5 || plan.Protocol != "transcode" {
		t.Fatalf("headset 5760 h264 = %+v", plan)
	}
	// 10-bit H.264 is not headset direct-play material.
	vr.Width, vr.Height, vr.PixelFormat = 4096, 2048, "yuv420p10le"
	if plan := Decide(vr, hs); plan.Level != 5 {
		t.Fatalf("headset 10bit h264 = %+v", plan)
	}
	// HEVC direct-plays when the browser reports decode support for its bit
	// depth (Pico: decode=hevc,hevc10,hev1) — the Emby behaviour: the Pico
	// browser hardware-decodes 8K HEVC. Up to 8192 wide.
	vr.PixelFormat = "yuv420p"
	vr.VideoCodec = "hevc"
	vr.Width, vr.Height = 8192, 4096
	hsDecode := Capabilities{Headset: true, Decode: ParseDecode("hevc,hevc10")}
	if plan := Decide(vr, hsDecode); plan.Level != 1 || plan.Protocol != "range" {
		t.Fatalf("headset 8K hevc 8bit with decode = %+v", plan)
	}
	// 10-bit HEVC needs hevc10; plain hevc is not enough.
	vr.PixelFormat = "yuv420p10le"
	if plan := Decide(vr, hsDecode); plan.Level != 1 {
		t.Fatalf("headset 8K hevc10 with hevc10 = %+v", plan)
	}
	if plan := Decide(vr, Capabilities{Headset: true, Decode: ParseDecode("hevc")}); plan.Level != 5 {
		t.Fatalf("headset 8K hevc10 without hevc10 = %+v", plan)
	}
	// HEVC without any decode claim is transcoded (no blind direct play).
	vr.PixelFormat = "yuv420p"
	if plan := Decide(vr, hs); plan.Level != 5 || plan.Reason != "headset: codec/width/decode not direct-playable: transcode" {
		t.Fatalf("headset hevc without decode = %+v", plan)
	}
	// HEVC wider than 8192 is transcoded even with decode support.
	vr.Width, vr.Height = 10240, 5120
	if plan := Decide(vr, hsDecode); plan.Level != 5 {
		t.Fatalf("headset 10240 hevc = %+v", plan)
	}
	vr.Width, vr.Height = 4096, 2048
	// Direct-play still needs browser-playable audio; dts goes to the
	// H.264 HLS level (video copy, audio re-encoded) rather than range.
	vr.VideoCodec = "h264"
	vr.AudioCodec = "dts"
	if plan := Decide(vr, hs); plan.Level != 4 || plan.Protocol != "hls" {
		t.Fatalf("headset h264 + dts = %+v", plan)
	}
	// A client may still send maxBitrate/maxWidth; on a headset they are
	// ignored for the direct-play decision.
	capped := Capabilities{Headset: true, MaxBitrate: 8_000_000, MaxWidth: 1920}
	vr.AudioCodec = "aac"
	if plan := Decide(vr, capped); plan.Level != 1 {
		t.Fatalf("headset with stale caps = %+v", plan)
	}
	// HLSCaps: headset gets the fixed 1920/8M transcode target; others keep
	// whatever they sent.
	if w, b := HLSCaps(capped); w != HeadsetHLSWidth || b != HeadsetHLSBitrate {
		t.Fatalf("HLSCaps headset = %d/%d", w, b)
	}
	if w, b := HLSCaps(Capabilities{MaxWidth: 1280, MaxBitrate: 4_000_000}); w != 1280 || b != 4_000_000 {
		t.Fatalf("HLSCaps plain = %d/%d", w, b)
	}
	if w, b := HLSCaps(Capabilities{}); w != 0 || b != 0 {
		t.Fatalf("HLSCaps desktop = %d/%d", w, b)
	}
	// Sanity: the same 4K file on a non-headset client with the old flat
	// cap still transcodes (desktop behaviour unchanged).
	flat := Capabilities{MaxBitrate: 8_000_000, MaxWidth: 1920}
	if plan := Decide(vr, flat); plan.Level != 5 || plan.Reason != "exceeds client bitrate/width limit: transcode" {
		t.Fatalf("flat cap unchanged = %+v", plan)
	}
}
