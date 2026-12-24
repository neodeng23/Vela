package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
)

func runFFprobe(ctx context.Context, path string) (*Profile, error) {
	cmd := exec.CommandContext(ctx, "ffprobe",
		"-v", "error", "-print_format", "json", "-show_format", "-show_streams", path)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("probe: ffprobe failed: %w", err)
	}
	var doc struct {
		Format struct {
			FormatName string `json:"format_name"`
			Duration   string `json:"duration"`
			BitRate    string `json:"bit_rate"`
		} `json:"format"`
		Streams []struct {
			Index        int               `json:"index"`
			CodecType    string            `json:"codec_type"`
			CodecName    string            `json:"codec_name"`
			Width        int               `json:"width"`
			Height       int               `json:"height"`
			PixFmt       string            `json:"pix_fmt"`
			Channels     int               `json:"channels"`
			RFrameRate   string            `json:"r_frame_rate"`
			AvgFrameRate string            `json:"avg_frame_rate"`
			Tags         map[string]string `json:"tags"`
			Disposition  map[string]int    `json:"disposition"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		return nil, fmt.Errorf("probe: ffprobe JSON: %w", err)
	}
	p := &Profile{}
	switch {
	case strings.Contains(doc.Format.FormatName, "mp4"):
		p.Container = "mp4"
	case strings.Contains(doc.Format.FormatName, "matroska"):
		p.Container = "mkv"
	case strings.Contains(doc.Format.FormatName, "avi"):
		p.Container = "avi"
	default:
		p.Container = strings.Split(doc.Format.FormatName, ",")[0]
	}
	if d, err := strconv.ParseFloat(doc.Format.Duration, 64); err == nil {
		p.DurationSec = roundSeconds(d)
	}
	if b, err := strconv.ParseInt(doc.Format.BitRate, 10, 64); err == nil {
		p.Bitrate = b
	}
	for _, s := range doc.Streams {
		// media_stream only holds video/audio/subtitle; ffprobe also reports
		// data / attachment tracks which have no home in the schema.
		switch s.CodecType {
		case "video", "audio", "subtitle":
		default:
			continue
		}
		st := Stream{
			Index:    s.Index,
			Kind:     s.CodecType,
			Codec:    s.CodecName,
			Language: s.Tags["language"],
			Title:    s.Tags["title"],
			Channels: s.Channels,
			Default:  s.Disposition["default"] != 0,
			Forced:   s.Disposition["forced"] != 0,
		}
		p.Streams = append(p.Streams, st)
		switch s.CodecType {
		case "video":
			if p.VideoCodec == "" {
				p.VideoCodec = s.CodecName
				p.Width = s.Width
				p.Height = s.Height
				p.PixelFormat = s.PixFmt
				p.FPS = parseRate(s.RFrameRate)
				if p.FPS == 0 {
					p.FPS = parseRate(s.AvgFrameRate)
				}
			}
		case "audio":
			if p.AudioCodec == "" {
				p.AudioCodec = s.CodecName
			}
		}
	}
	return p, nil
}

func parseRate(s string) float64 {
	num, den, ok := strings.Cut(s, "/")
	if !ok {
		f, _ := strconv.ParseFloat(s, 64)
		return f
	}
	n, err1 := strconv.ParseFloat(num, 64)
	d, err2 := strconv.ParseFloat(den, 64)
	if err1 != nil || err2 != nil || d == 0 {
		return 0
	}
	f := n / d
	if math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 || f > 240 {
		return 0
	}
	return f
}
