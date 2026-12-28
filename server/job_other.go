//go:build !windows

package main

// setupProcessJob is a no-op outside Windows. Windows uses a Job Object so
// the updater can terminate a server without leaving ffmpeg/ffprobe orphans.
func setupProcessJob() func() { return func() {} }
