// Package scan implements the library scan pipeline: enumerate files (115
// recursive listing or local WalkDir), reconcile against media_file rows,
// name, probe and attach works.
package scan

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/c115"
	"github.com/neodeng23/Vela/core/model"
)

// C115 is the subset of *c115.Client the scanner needs.
type C115 interface {
	WalkFiles(ctx context.Context, cid string, fn func(c115.Entry) error, onPage func(offset, total int)) error
	CategoryPath(ctx context.Context, cid string) (string, []c115.PathNode, error)
	DirectURLs(ctx context.Context, pickcodes []string) (map[string]c115.DirectURL, error)
	NewRangeReader(ctx context.Context, pickcode string) (*c115.RangeReader, error)
	GetFileByID(ctx context.Context, fid string) (*c115.Entry, error)
}

// Scanner runs one library scan at a time against a DB.
type Scanner struct {
	Q    *model.Queries
	C115 C115
	Now  func() time.Time
	// SkipProbe makes this an existence-only pass: enumerate the source and
	// register files that are not known yet, without probing video bytes or
	// retrying failed probes. Existing valid rows are left untouched; a later
	// normal scan will probe the newly inserted rows (probed_at stays NULL).
	SkipProbe bool
	// LocalProbeTimeout overrides the default pre-walk open probe bound
	// (localProbeTimeout). Zero means default; tests set it short.
	LocalProbeTimeout time.Duration
	// openDir is the directory open used by the pre-walk probe. Nil means
	// os.Open; tests substitute an open that never returns.
	openDir func(string) (*os.File, error)
}

// Progress is passed to the optional progress callback.
type Progress struct {
	Phase string
	Done  int
	Total int
}

// Stat summarises one scan run.
type Stat struct {
	LibraryID   int64 `json:"library_id"`
	Seen        int   `json:"seen"`
	New         int   `json:"new"`
	Changed     int   `json:"changed"`
	Vanished    int   `json:"vanished"`
	Moved       int   `json:"moved"`
	Matched     int   `json:"matched"`
	Unmatched   int   `json:"unmatched"`
	Probed      int   `json:"probed"`
	ProbeFailed int   `json:"probe_failed"`
	ProbeRisk   int   `json:"probe_risk"`
	NonVideo    int   `json:"non_video"`
	// Stage durations in milliseconds (listing / confirming vanished / process).
	MsListing int64 `json:"ms_listing"`
	MsConfirm int64 `json:"ms_confirm"`
	MsProcess int64 `json:"ms_process"`
}

func (s *Scanner) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Scanner) nowStr() string {
	return s.now().UTC().Format(time.RFC3339)
}

// fileKind classifies a file by extension. Empty means "not a media file"
// (torrents, junk) and the scanner skips it. Image files are scanned as
// file-level items shown in the folder browser (never as works).
func fileKind(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4", ".m4v", ".mkv", ".avi", ".wmv", ".rmvb", ".rm", ".mov",
		".mpg", ".mpeg", ".ts", ".m2ts", ".flv", ".webm", ".vob", ".iso", ".3gp", ".asf":
		return "video"
	case ".srt", ".ass", ".ssa", ".vtt", ".sub", ".idx", ".sup":
		return "subtitle"
	case ".m4a", ".mp3", ".flac", ".wav", ".aac", ".ogg", ".opus":
		return "audio"
	case ".nfo":
		return "nfo"
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp", ".avif":
		return "image"
	}
	return ""
}

type snapFile struct {
	Key          string // cid (115) or relative_path (local)
	CID          string
	Pickcode     string
	ParentCID    string
	SHA1         string
	RelativePath string
	FileName     string
	Size         int64
	MtimeNs      int64
	Kind         string
	DirParts     []string
}

type videoRef struct {
	workID     sql.NullInt64
	status     string
	parseError string
	stem       string
}

type scanState struct {
	lib       model.Library
	videoIdx  map[string]videoRef // "dirKey\x00stem" -> ref
	stat      Stat
	progress  func(Progress)
	processed int
	total     int
}

func dirKey(parts []string) string { return strings.Join(parts, "/") }

func (st *scanState) setProgress(phase string) {
	if st.progress != nil {
		st.progress(Progress{Phase: phase, Done: st.processed, Total: st.total})
	}
}

// Scan runs a full incremental scan for one library. It enumerates the whole
// library source first; when enumeration fails nothing is written.
func (s *Scanner) Scan(ctx context.Context, lib model.Library, progress func(Progress)) (Stat, error) {
	existing, err := s.Q.ListMediaFilesByLibrary(ctx, lib.ID)
	if err != nil {
		return Stat{}, err
	}
	listingStart := time.Now()
	var snaps []snapFile
	if lib.Source == "115" {
		snaps, err = s.snapshot115(ctx, lib, existing, progress)
	} else {
		snaps, err = s.snapshotLocal(ctx, lib, progress)
	}
	msListing := time.Since(listingStart).Milliseconds()
	if err != nil {
		return Stat{}, err
	}

	byKey := make(map[string]model.ListMediaFilesByLibraryRow, len(existing))
	for _, row := range existing {
		var key string
		if lib.Source == "115" {
			key = row.Cid.String
		} else {
			key = row.RelativePath
		}
		if key != "" {
			byKey[key] = row
		}
	}

	st := &scanState{
		lib:      lib,
		videoIdx: map[string]videoRef{},
		stat:     Stat{LibraryID: lib.ID, Seen: len(snaps), MsListing: msListing},
		progress: progress,
	}

	type task struct {
		snap    *snapFile
		row     *model.ListMediaFilesByLibraryRow
		reprobe bool
	}
	var videoTasks, otherTasks []task
	var probeRetry []model.ListMediaFilesByLibraryRow

	// A 115 file absent from this library's rows may still be known: the same
	// cid can have been moved here from another Vela library. Adopt that row
	// (library_id + path follow the file) instead of inserting a duplicate —
	// a move keeps the record.
	if lib.Source == "115" && s.C115 != nil {
		for i := range snaps {
			sf := &snaps[i]
			if sf.CID == "" {
				continue
			}
			if _, ok := byKey[sf.Key]; ok {
				continue
			}
			prev, perr := s.Q.GetMediaFileByCid(ctx, ns(sf.CID))
			if errors.Is(perr, sql.ErrNoRows) {
				continue
			}
			if perr != nil {
				return st.stat, perr
			}
			if prev.LibraryID == lib.ID {
				continue
			}
			if uerr := s.Q.UpdateMediaFileLocation(ctx, model.UpdateMediaFileLocationParams{
				LibraryID: lib.ID, ParentCid: ns(sf.ParentCID), RelativePath: sf.RelativePath, FileName: sf.FileName, ID: prev.ID,
			}); uerr != nil {
				return st.stat, uerr
			}
			moved := rowFromMediaFile(prev)
			moved.LibraryID = lib.ID
			moved.ParentCid = ns(sf.ParentCID)
			moved.RelativePath = sf.RelativePath
			moved.FileName = sf.FileName
			if rerr := s.rematchRow(ctx, lib, moved); rerr != nil {
				return st.stat, rerr
			}
			byKey[sf.Key] = moved
			st.stat.Moved++
		}
	}

	seen := make(map[string]bool, len(snaps))
	for i := range snaps {
		sf := &snaps[i]
		if seen[sf.Key] {
			continue // duplicate row inside one listing (paging race)
		}
		seen[sf.Key] = true
		row, ok := byKey[sf.Key]
		if !ok {
			if sf.Kind == "video" {
				videoTasks = append(videoTasks, task{snap: sf})
			} else {
				otherTasks = append(otherTasks, task{snap: sf})
			}
			continue
		}
		rowCopy := row
		if s.SkipProbe {
			// Existence-only: only new files and invalid rows that reappeared
			// need attention. Never probe, retry probes, or rewrite valid rows.
			if row.Valid == 0 {
				t := task{snap: sf, row: &rowCopy}
				if sf.Kind == "video" {
					videoTasks = append(videoTasks, t)
				} else {
					otherTasks = append(otherTasks, t)
				}
			}
			continue
		}
		changed := storageChanged(sf, row)
		switch {
		case changed:
			reprobe := sf.Kind == "video" && (row.Sha1.String != sf.SHA1 || row.SizeBytes != sf.Size || !row.ProbedAt.Valid)
			t := task{snap: sf, row: &rowCopy, reprobe: reprobe}
			if sf.Kind == "video" {
				videoTasks = append(videoTasks, t)
			} else {
				otherTasks = append(otherTasks, t)
			}
		case row.Valid == 0:
			t := task{snap: sf, row: &rowCopy, reprobe: false}
			if sf.Kind == "video" {
				videoTasks = append(videoTasks, t)
			} else {
				otherTasks = append(otherTasks, t)
			}
		case sf.Kind == "video" && needsProbeRetry(row, s.now()):
			probeRetry = append(probeRetry, row)
		}
	}

	// Vanished files: only reachable because enumeration succeeded above.
	// On 115 a missing listing entry is confirmed with the source first (a
	// listing can miss a file it still serves; a file moved to another Vela
	// library is relocated, not forgotten).
	confirmStart := time.Now()
	var vanished []model.ListMediaFilesByLibraryRow
	for key, row := range byKey {
		if !seen[key] && row.Valid == 1 {
			vanished = append(vanished, row)
		}
	}
	if len(vanished) > 0 && lib.Source == "115" && s.C115 != nil {
		confirmed, cerr := s.confirmVanished115(ctx, st, vanished)
		if cerr != nil {
			return st.stat, cerr
		}
		vanished = confirmed
	}
	st.stat.MsConfirm = time.Since(confirmStart).Milliseconds()
	for _, row := range vanished {
		if err := s.Q.MarkMediaFileInvalid(ctx, row.ID); err != nil {
			return st.stat, err
		}
		st.stat.Vanished++
		// A work exists only while it has a valid file: losing the last one
		// deletes the record instead of leaving an orphan work.
		if row.WorkID.Valid {
			if _, perr := s.Q.PruneOrphanWork(ctx, row.WorkID.Int64); perr != nil {
				return st.stat, perr
			}
		}
	}

	st.total = len(videoTasks) + len(probeRetry) + len(otherTasks)
	st.setProgress("starting")
	processStart := time.Now()

	// Videos first, then side files (which may attach to a sibling video).
	// Direct URLs are fetched in chunks just before probing so one batched
	// downurl call covers probeChunkSize files and the URLs are still fresh
	// when the CDN range reads happen.
	for start := 0; start < len(videoTasks); start += probeChunkSize {
		end := start + probeChunkSize
		if end > len(videoTasks) {
			end = len(videoTasks)
		}
		chunk := videoTasks[start:end]
		var pcs []string
		if !s.SkipProbe {
			for _, t := range chunk {
				if t.snap.Pickcode != "" && videoTaskNeedsProbe(t.row, t.reprobe) {
					pcs = append(pcs, t.snap.Pickcode)
				}
			}
		}
		s.prefetchDirect(ctx, lib, pcs)
		for _, t := range chunk {
			if err := ctx.Err(); err != nil {
				return st.stat, err
			}
			if err := s.processVideo(ctx, st, t.snap, t.row, t.reprobe); err != nil {
				return st.stat, err
			}
		}
	}
	for start := 0; start < len(probeRetry); start += probeChunkSize {
		end := start + probeChunkSize
		if end > len(probeRetry) {
			end = len(probeRetry)
		}
		var pcs []string
		for _, row := range probeRetry[start:end] {
			if row.Pickcode.Valid && row.Pickcode.String != "" {
				pcs = append(pcs, row.Pickcode.String)
			}
		}
		s.prefetchDirect(ctx, lib, pcs)
		for _, row := range probeRetry[start:end] {
			if err := ctx.Err(); err != nil {
				return st.stat, err
			}
			sf := snapFromRow(row)
			if err := s.reprobeRow(ctx, st, sf, row); err != nil {
				return st.stat, err
			}
		}
	}
	for _, t := range otherTasks {
		if err := ctx.Err(); err != nil {
			return st.stat, err
		}
		if t.snap.Kind == "image" {
			if err := s.processImage(ctx, st, t.snap, t.row); err != nil {
				return st.stat, err
			}
		} else if err := s.processOther(ctx, st, t.snap, t.row); err != nil {
			return st.stat, err
		}
	}
	st.stat.MsProcess = time.Since(processStart).Milliseconds()
	return st.stat, nil
}
