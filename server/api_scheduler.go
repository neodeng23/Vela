package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/region"
)

var (
	errScanRunning = errors.New("a scan is already running for this library")
	errScanNo115   = errors.New("115 client not configured (login first)")
	errScanType115 = errors.New("115 client does not support scanning")
)

type libraryScanConfig struct {
	ScanIntervalMinutes int `json:"scan_interval_minutes"`
}

func parseScanConfig(raw string) libraryScanConfig {
	var c libraryScanConfig
	if raw != "" {
		_ = jsonUnmarshalString(raw, &c)
	}
	return c
}

// scanAutoAnchorKey holds one library's scheduled-scan countdown anchor
// (RFC3339 UTC): the next scheduled run fires at anchor + interval. Saving the
// schedule writes the anchor (so the first run lands one interval after the
// save) and every scheduled run start moves it, and because it lives in the
// setting table a server restart does not reset the countdown.
func scanAutoAnchorKey(libID int64) string {
	return "scan.auto_anchor." + strconv.FormatInt(libID, 10)
}

func (s *server) scanAutoAnchor(ctx context.Context, libID int64) (time.Time, bool) {
	raw, err := s.q.GetSetting(ctx, scanAutoAnchorKey(libID))
	if err != nil {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(raw))
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func (s *server) setScanAutoAnchor(ctx context.Context, libID int64, at time.Time) {
	if err := s.q.SetSetting(ctx, model.SetSettingParams{
		Key:       scanAutoAnchorKey(libID),
		Value:     at.UTC().Format(time.RFC3339),
		UpdatedAt: model.Now(),
	}); err != nil {
		slog.Warn("scheduled scan: save anchor failed", "library", libID, "err", err)
	}
}

func (s *server) clearScanAutoAnchor(ctx context.Context, libID int64) {
	if err := s.q.DeleteSetting(ctx, scanAutoAnchorKey(libID)); err != nil {
		slog.Warn("scheduled scan: clear anchor failed", "library", libID, "err", err)
	}
}

// handlePatchLibrary updates scan_settings (scheduled scan interval in
// minutes) and visibility. scan_settings is stored as the caller supplied
// JSON object; scanning itself is started manually from the library page or
// by the interval scheduler.
func (s *server) handlePatchLibrary(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid library id")
		return
	}
	var req struct {
		ScanSettings jsonRaw `json:"scan_settings"`
		Visibility   *string `json:"visibility"`
		Region       *string `json:"region"`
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
	intervalSaved := false
	intervalMin := 0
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
			intervalMin = cfg.ScanIntervalMinutes
		}
		intervalSaved = true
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
	reg := lib.Region
	if req.Region != nil {
		if !region.Valid(*req.Region) {
			writeError(w, http.StatusBadRequest, "invalid region")
			return
		}
		reg = *req.Region
	}
	if err := s.q.UpdateLibraryScanSettings(r.Context(), model.UpdateLibraryScanSettingsParams{
		ScanSettings: settings, Visibility: vis, Region: reg, ID: id,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	lib.ScanSettings = settings
	lib.Visibility = vis
	if intervalSaved {
		// Saving the schedule restarts the countdown: the first run lands one
		// interval after this save.
		if intervalMin > 0 {
			s.setScanAutoAnchor(r.Context(), id, time.Now())
		} else {
			s.clearScanAutoAnchor(r.Context(), id)
		}
	}
	out := libraryJSONFromModel(lib)
	out.NextScheduledAt = s.nextScheduledAt(r.Context(), id, settings)
	writeJSON(w, http.StatusOK, out)
}

// runScheduler polls once every 10s and starts the scheduled run for libraries
// whose scan anchor + scan_settings.scan_interval_minutes has elapsed. A
// scheduled run scans, then scrapes the library's unscraped works once the
// scan added something. Local library scanning is otherwise manual
// (POST /api/libraries/{id}/scan); there is no directory watcher.
func (s *server) runScheduler(ctx context.Context) {
	if s.schedulerTickDur <= 0 {
		s.schedulerTickDur = 10 * time.Second
	}
	s.schedulerTick(ctx, time.Now())
	t := time.NewTicker(s.schedulerTickDur)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			s.schedulerTick(ctx, now)
		}
	}
}

func (s *server) schedulerTick(ctx context.Context, now time.Time) {
	libs, err := s.q.ListLibraries(ctx)
	if err != nil {
		return
	}
	for _, lib := range libs {
		cfg := parseScanConfig(lib.ScanSettings)
		if cfg.ScanIntervalMinutes <= 0 {
			continue
		}
		anchor, ok := s.scanAutoAnchor(ctx, lib.ID)
		if !ok {
			// No anchor yet (first tick after an interval was set by an older
			// build): start counting from now instead of firing immediately.
			s.setScanAutoAnchor(ctx, lib.ID, now)
			continue
		}
		interval := time.Duration(cfg.ScanIntervalMinutes) * time.Minute
		if now.Before(anchor.Add(interval)) {
			continue
		}
		// A scan or scrape is still running for this library: keep the anchor
		// and retry on the next tick so the two never overlap.
		if s.libraryBusy(ctx, lib.ID) {
			continue
		}
		if _, err := s.enqueueScan(ctx, lib, false, jobTriggerSchedule); err != nil {
			if !errors.Is(err, errScanRunning) {
				slog.Warn("scheduled scan failed to start", "library", lib.Name, "err", err)
			}
			continue
		}
		slog.Info("scheduled scan started", "library", lib.Name)
		s.setScanAutoAnchor(ctx, lib.ID, now)
	}
}

// libraryBusy reports whether a scan or scrape job is running for the library.
func (s *server) libraryBusy(ctx context.Context, libID int64) bool {
	id := sql.NullInt64{Int64: libID, Valid: true}
	for _, typ := range []string{"scan", "scrape"} {
		n, err := s.q.HasRunningJobForLibrary(ctx, model.HasRunningJobForLibraryParams{Type: typ, LibraryID: id})
		if err != nil || n > 0 {
			return true
		}
	}
	return false
}
