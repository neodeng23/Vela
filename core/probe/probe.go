// Package probe extracts the media profile (container / codecs / dimensions /
// duration / streams) of a video file.
//
// mp4/mov (moov) and mkv/webm (EBML header) are parsed in-process from a small
// number of header bytes so scanning never has to stream whole files over
// 115's Range API. Other containers fall back to ffprobe: on local files it
// reads the path directly, for remote files the first 4 MiB are copied to a
// temp file first.
package probe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Profile is the persisted media profile of one video file.
type Profile struct {
	Container        string
	VideoCodec       string
	AudioCodec       string
	PixelFormat      string
	Width            int
	Height           int
	Bitrate          int64
	FPS              float64
	DurationSec      int64
	HasBFramesNoCTTS bool
	Streams          []Stream
}

// Stream is one ffprobe-like track of the file.
type Stream struct {
	Index    int
	Kind     string // video | audio | subtitle
	Codec    string
	Language string
	Title    string
	Channels int
	Default  bool
	Forced   bool
}

// Source describes the file to probe.
type Source struct {
	R    io.ReaderAt // header bytes source (local os.File or c115 RangeReader)
	Size int64
	Name string // original file name (extension decides the fast path)
	// LocalPath, when non-empty, lets ffprobe open the file directly.
	LocalPath string
}

// ErrUnsupported means no probe path could handle the file.
var ErrUnsupported = errors.New("probe: unsupported container")

const ffprobeMaxRead = 4 << 20 // remote ffprobe fallback reads at most this much

// Probe dispatches on the file extension.
func Probe(ctx context.Context, src Source) (*Profile, error) {
	ext := strings.ToLower(filepath.Ext(src.Name))
	switch ext {
	case ".mp4", ".m4v", ".mov":
		if p, err := probeMP4(src); err == nil {
			return p, nil
		}
	case ".mkv", ".webm":
		if p, err := probeMKV(src); err == nil {
			return p, nil
		}
	}
	p, err := probeFFprobe(ctx, src)
	if err != nil {
		return nil, err
	}
	if src.LocalPath == "" {
		refineRemoteDuration(src, p)
	}
	return p, nil
}

// refineRemoteDuration corrects the duration of remote files: probeFFprobe
// only feeds ffprobe the first 4 MiB, and for these containers ffprobe then
// reports how long the sampled packets last (a few seconds) instead of the
// real length. asf/avi record it in the file header, mpeg/mpegts in the PES
// timestamps at the start and the end, ogg in the last page's granule
// position. The parser is chosen by the probed container, not the extension
// (e.g. an .avi named file that is really ASF).
func refineRemoteDuration(src Source, p *Profile) {
	if src.R == nil || src.Size <= 0 {
		return
	}
	var (
		d  int64
		ok bool
	)
	switch p.Container {
	case "asf":
		d, ok = asfDuration(src.R, src.Size)
	case "avi":
		d, ok = aviDuration(src.R, src.Size)
	case "mpegts", "mpeg":
		d, ok = mpegPESDuration(src.R, src.Size)
	case "ogg":
		d, ok = oggDuration(src.R, src.Size)
	default:
		return
	}
	if !ok || d <= 0 {
		return
	}
	p.DurationSec = d
	p.Bitrate = guessBitrate(src.Size, d)
}

func containerName(ext string) string {
	switch ext {
	case ".mp4", ".m4v":
		return "mp4"
	case ".mov":
		return "mov"
	case ".mkv":
		return "mkv"
	case ".webm":
		return "webm"
	default:
		return strings.TrimPrefix(ext, ".")
	}
}

func roundSeconds(d float64) int64 {
	if d <= 0 {
		return 0
	}
	if d < 1 {
		return 1
	}
	return int64(d + 0.5)
}

func guessBitrate(size int64, durSec int64) int64 {
	if size <= 0 || durSec <= 0 {
		return 0
	}
	return size * 8 / durSec
}

// probeFFprobe runs ffprobe on a local path, or on the first 4 MiB of a
// remote source copied to a temp file.
func probeFFprobe(ctx context.Context, src Source) (*Profile, error) {
	path := src.LocalPath
	var tmp string
	if path == "" {
		if src.R == nil || src.Size <= 0 {
			return nil, ErrUnsupported
		}
		f, err := os.CreateTemp("", "vela-probe-*")
		if err != nil {
			return nil, err
		}
		tmp = f.Name()
		n := src.Size
		if n > ffprobeMaxRead {
			n = ffprobeMaxRead
		}
		buf := make([]byte, n)
		if _, err := src.R.ReadAt(buf, 0); err != nil && err != io.EOF {
			f.Close()
			os.Remove(tmp)
			return nil, err
		}
		if _, err := f.Write(buf); err != nil {
			f.Close()
			os.Remove(tmp)
			return nil, err
		}
		f.Close()
		path = tmp
	}
	defer func() {
		if tmp != "" {
			os.Remove(tmp)
		}
	}()

	p, err := runFFprobe(ctx, path)
	if err != nil {
		return nil, err
	}
	if p.Container == "" {
		p.Container = containerName(strings.ToLower(filepath.Ext(src.Name)))
	}
	if p.Bitrate == 0 {
		p.Bitrate = guessBitrate(src.Size, p.DurationSec)
	}
	return p, nil
}

var _ = fmt.Sprintf
