package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/transcode"
)

// hlsSessionSegments is how many 6-second segments one ffmpeg session produces
// in a row (12 * 6s = 72s of content).
//
// One session reads the source sequentially from a single seek. Before, every
// segment spawned its own ffmpeg with `-ss <start>`: on a 115 source each
// segment paid a fresh HTTP Range seek (~2.7s of a 3.5s segment; 36s of
// content took 21s). A single session encoded the same 36s in ~6s, and its
// output keeps filling while hls.js plays out of its 30s buffer.
const hlsSessionSegments = 12

// hlsSession is one running ffmpeg segment run for a cache directory.
type hlsSession struct {
	dir              string
	startIdx, endIdx int // covers segments [startIdx, endIdx)
	cancel           context.CancelFunc
	done             chan struct{}
	err              error // valid after done is closed
}

// hlsSessionParams are the per-directory transcode parameters of a segment
// request (they also name its cache dir).
type hlsSessionParams struct {
	dir        string
	segCount   int
	maxWidth   int
	maxBitrate int64
	audioOrd   int
	subStream  int
}

func hlsSegmentFile(dir string, idx int) string {
	return filepath.Join(dir, fmt.Sprintf("seg_%05d.ts", idx))
}

func hlsSegmentReady(dir string, idx int) bool {
	st, err := os.Stat(hlsSegmentFile(dir, idx))
	return err == nil && st.Size() > 0
}

// firstMissingHLSSegment returns the lowest segment index in [from, end) that
// has not been produced yet, or -1 when the whole range exists.
func firstMissingHLSSegment(dir string, from, end int) int {
	for i := from; i < end; i++ {
		if !hlsSegmentReady(dir, i) {
			return i
		}
	}
	return -1
}

// cancelAllHLSSessions stops every running segment run (server shutdown).
func (s *server) cancelAllHLSSessions() {
	s.hlsMu.Lock()
	for _, run := range s.hlsRuns {
		run.cancel()
	}
	s.hlsMu.Unlock()
}

// startHLSSessionLocked starts a run covering [idx, idx+hlsSessionSegments).
// Caller holds s.hlsMu.
func (s *server) startHLSSessionLocked(f model.MediaFile, lib model.Library, p hlsSessionParams, idx int) *hlsSession {
	ctx, cancel := context.WithCancel(context.Background())
	end := idx + hlsSessionSegments
	if end > p.segCount {
		end = p.segCount
	}
	run := &hlsSession{dir: p.dir, startIdx: idx, endIdx: end, cancel: cancel, done: make(chan struct{})}
	s.hlsRuns[p.dir] = run
	go s.runHLSSession(ctx, run, f, lib, p)
	return run
}

// waitHLSSegment returns once segment idx exists in p.dir. A missing segment
// starts a sequential ffmpeg session at idx (replacing a session that covers
// another index range); concurrent waiters share the running session.
func (s *server) waitHLSSegment(ctx context.Context, f model.MediaFile, lib model.Library, p hlsSessionParams, idx int) error {
	for {
		if hlsSegmentReady(p.dir, idx) {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		s.hlsMu.Lock()
		run := s.hlsRuns[p.dir]
		if run == nil || idx < run.startIdx || idx >= run.endIdx {
			if run != nil {
				run.cancel()
			}
			run = s.startHLSSessionLocked(f, lib, p, idx)
		}
		s.hlsMu.Unlock()

		select {
		case <-run.done:
			if hlsSegmentReady(p.dir, idx) {
				return nil
			}
			if run.err != nil {
				return run.err
			}
			return fmt.Errorf("hls session ended without segment %d", idx)
		case <-time.After(100 * time.Millisecond):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// runHLSSession drives one ffmpeg segment run: try the platform encoder
// attempts in order, resuming each from the first missing segment, until the
// whole [startIdx, endIdx) window is on disk or the session is cancelled.
func (s *server) runHLSSession(ctx context.Context, run *hlsSession, f model.MediaFile, lib model.Library, p hlsSessionParams) {
	defer close(run.done)
	defer func() {
		s.hlsMu.Lock()
		if s.hlsRuns[p.dir] == run {
			delete(s.hlsRuns, p.dir)
		}
		s.hlsMu.Unlock()
		_ = os.Remove(filepath.Join(p.dir, "session.m3u8"))
		prunePlaybackCache(s.dataDir, playbackCacheMaxBytes)
	}()

	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		run.err = err
		return
	}
	input := s.mediaInput(f, lib)
	srcWidth := int(f.Width.Int64)
	needScale := p.maxWidth > 0 && srcWidth > p.maxWidth
	attempts := transcode.HostSegmentAttempts(f.VideoCodec.String, needScale)
	if p.subStream > 0 {
		// Subtitle burn-in (sub2video overlay) runs on software frames: skip
		// hardware-decoder attempts (software decode + VideoToolbox encode is
		// ~2.9s/segment with -t before -i).
		sw := attempts[:0]
		for _, a := range attempts {
			if a.HWAccel == "" {
				sw = append(sw, a)
			}
		}
		if len(sw) == 0 {
			sw = []transcode.SegmentAttempt{{Name: "libx264", Encoder: "libx264"}}
		}
		attempts = sw
	}

	cur := run.startIdx
	var lastErr error
	for _, a := range attempts {
		if ctx.Err() != nil {
			lastErr = ctx.Err()
			break
		}
		cur = firstMissingHLSSegment(p.dir, cur, run.endIdx)
		if cur < 0 {
			lastErr = nil
			break
		}
		count := run.endIdx - cur
		args := transcode.HLSSegmentArgs(input, p.dir, hlsSegmentSeconds, float64(cur)*hlsSegmentSeconds,
			cur, count, srcWidth, p.maxWidth, p.maxBitrate, p.audioOrd, a, p.subStream)
		// Unique per session: Manager.Run joins callers by key, and a replaced
		// session must not join the cancelled job that is still winding down.
		key := fmt.Sprintf("hls:%s:%p", p.dir, run)
		err := s.transcodeManager().Run(ctx, key, func(jobCtx context.Context) error {
			execCtx, cancel := context.WithTimeout(jobCtx, time.Duration(count)*transcode.SegmentTimeout)
			defer cancel()
			if lib.Source == "115" {
				// A 115 direct link allows only 2 upstream connections (c=2)
				// and one ffmpeg opens up to 2 HTTP Range connections by
				// itself. If two ffmpeg processes read the same pickcode
				// through relayGate(2) they deadlock waiting for each other's
				// slots; serialize all ffmpeg reads of one 115 pickcode (like
				// SakuraMedia's Semaphore(2) lease, but one reader per lease).
				gateKey := f.Pickcode.String
				if gateKey == "" {
					gateKey = fmt.Sprintf("file:%d", f.ID)
				}
				release, aerr := s.hlsSourceGate.acquire(execCtx, gateKey)
				if aerr != nil {
					return aerr
				}
				defer release()
			}
			return s.transcodeManager().Exec(execCtx, args)
		})
		if err == nil {
			lastErr = nil
			break
		}
		lastErr = err
	}
	run.err = lastErr
}
