//go:build windows

package main

import (
	"log/slog"
	"unsafe"

	"golang.org/x/sys/windows"
)

// setupProcessJob puts this server process into a Job Object with
// KILL_ON_JOB_CLOSE. Every ffmpeg/ffprobe child spawned by the server
// inherits the job, so when the server exits (normally or because the
// updater terminated it) Windows closes the last job handle and terminates
// any children that are still running. The returned function closes the
// job handle; call it when the server is shutting down.
//
// If the process is already inside a job that does not allow nesting,
// assignment fails. That is not fatal: the updater still cleans up
// ffmpeg/ffprobe by process tree / image path as a fallback.
func setupProcessJob() func() {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		slog.Warn("create process job failed", "err", err)
		return func() {}
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		slog.Warn("configure process job failed", "err", err)
		_ = windows.CloseHandle(job)
		return func() {}
	}
	if err := windows.AssignProcessToJobObject(job, windows.CurrentProcess()); err != nil {
		slog.Warn("assign process to job failed; updater fallback will clean children", "err", err)
		_ = windows.CloseHandle(job)
		return func() {}
	}
	return func() {
		if err := windows.CloseHandle(job); err != nil {
			slog.Warn("close process job failed", "err", err)
		}
	}
}
