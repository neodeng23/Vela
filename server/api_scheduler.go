package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/model"
)

var (
	errScanRunning = errors.New("a scan is already running for this library")
	errScanNo115   = errors.New("115 client not configured (login first)")
	errScanType115 = errors.New("115 client does not support scanning")
)

type libraryScanConfig struct {
	ScanIntervalMinutes int  `json:"scan_interval_minutes"`
	Watch               bool `json:"watch"`
}

func parseScanConfig(raw string) libraryScanConfig {
	var c libraryScanConfig
	if raw != "" {
		_ = jsonUnmarshalString(raw, &c)
	}
	return c
}

// handlePatchLibrary updates scan_settings (cron interval / watch toggle) and
// visibility. scan_settings is stored as the caller supplied JSON object.
func (s *server) handlePatchLibrary(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid library id")
		return
	}
	var req struct {
		ScanSettings jsonRaw `json:"scan_settings"`
		Visibility   *string `json:"visibility"`
	}
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	lib, err := s.q.GetLibrary(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	settings := lib.ScanSettings
	if len(req.ScanSettings) > 0 && string(req.ScanSettings) != "null" {
		var obj map[string]any
		if err := jsonUnmarshalBytes(req.ScanSettings, &obj); err != nil {
			writeError(w, http.StatusBadRequest, "scan_settings must be a JSON object")
			return
		}
		var cfg libraryScanConfig
		if err := jsonUnmarshalBytes(req.ScanSettings, &cfg); err == nil {
			if cfg.ScanIntervalMinutes < 0 {
				writeError(w, http.StatusBadRequest, "scan_interval_minutes must be >= 0")
				return
			}
		}
		settings = string(req.ScanSettings)
	}
	vis := lib.Visibility
	if req.Visibility != nil {
		v := strings.TrimSpace(*req.Visibility)
		if v == "" {
			writeError(w, http.StatusBadRequest, "visibility cannot be empty")
			return
		}
		vis = v
	}
	if err := s.q.UpdateLibraryScanSettings(r.Context(), model.UpdateLibraryScanSettingsParams{
		ScanSettings: settings, Visibility: vis, ID: id,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	lib.ScanSettings = settings
	lib.Visibility = vis
	writeJSON(w, http.StatusOK, libraryJSONFromModel(lib))
}

// schedulerState lives only in the server process: per-library last auto
// enqueue time and the last directory signature seen by the local watcher.
type schedulerState struct {
	lastAuto  map[int64]time.Time
	watchSig  map[int64]uint64
	lastWatch map[int64]time.Time
}

func newSchedulerState() *schedulerState {
	return &schedulerState{
		lastAuto:  map[int64]time.Time{},
		watchSig:  map[int64]uint64{},
		lastWatch: map[int64]time.Time{},
	}
}

// runScheduler polls once every 10s: it starts scans for libraries whose
// scan_settings.scan_interval_minutes elapsed, and watches local library
// directories (signature change => one incremental scan).
func (s *server) runScheduler(ctx context.Context) {
	if s.schedulerTickDur <= 0 {
		s.schedulerTickDur = 10 * time.Second
	}
	st := newSchedulerState()
	s.schedulerTick(ctx, st, time.Now())
	t := time.NewTicker(s.schedulerTickDur)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			s.schedulerTick(ctx, st, now)
		}
	}
}

func (s *server) schedulerTick(ctx context.Context, st *schedulerState, now time.Time) {
	libs, err := s.q.ListLibraries(ctx)
	if err != nil {
		return
	}
	for _, lib := range libs {
		cfg := parseScanConfig(lib.ScanSettings)
		if cfg.ScanIntervalMinutes > 0 {
			last := st.lastAuto[lib.ID]
			if last.IsZero() || now.Sub(last) >= time.Duration(cfg.ScanIntervalMinutes)*time.Minute {
				st.lastAuto[lib.ID] = now
				if _, err := s.enqueueScan(ctx, lib); err != nil && !errors.Is(err, errScanRunning) {
					slog.Warn("scheduled scan failed to start", "library", lib.Name, "err", err)
				} else if err == nil {
					slog.Info("scheduled scan started", "library", lib.Name)
				}
			}
		}
		if cfg.Watch && lib.Source == "local" && lib.RootPath.String != "" {
			sig, err := localDirSignature(lib.RootPath.String)
			if err != nil {
				continue
			}
			prev, seen := st.watchSig[lib.ID]
			st.watchSig[lib.ID] = sig
			if seen && prev != sig {
				if now.Sub(st.lastWatch[lib.ID]) < 3*time.Second {
					continue
				}
				st.lastWatch[lib.ID] = now
				if _, err := s.enqueueScan(ctx, lib); err != nil && !errors.Is(err, errScanRunning) {
					slog.Warn("watch scan failed to start", "library", lib.Name, "err", err)
				} else if err == nil {
					slog.Info("directory change detected; scan started", "library", lib.Name)
				}
			}
		} else {
			delete(st.watchSig, lib.ID)
		}
	}
}

// localDirSignature hashes path + size + mtime of every regular file under
// root. Directory listing order from WalkDir is lexical, so the hash is stable.
func localDirSignature(root string) (uint64, error) {
	h := fnv.New64a()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		_, _ = h.Write([]byte(p))
		_, _ = h.Write([]byte{0})
		_, _ = fmt.Fprintf(h, "%d:%d\n", info.Size(), info.ModTime().UnixNano())
		return nil
	})
	return h.Sum64(), err
}
