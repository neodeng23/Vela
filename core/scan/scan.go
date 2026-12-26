// Package scan implements the library scan pipeline: enumerate files (115
// recursive listing or local WalkDir), reconcile against media_file rows,
// name, probe and attach works.
package scan

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/c115"
	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/naming"
	"github.com/neodeng23/Vela/core/probe"
)

// C115 is the subset of *c115.Client the scanner needs.
type C115 interface {
	WalkFiles(ctx context.Context, cid string, fn func(c115.Entry) error) error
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
// (images, torrents, junk) and the scanner skips it.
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
	var snaps []snapFile
	if lib.Source == "115" {
		snaps, err = s.snapshot115(ctx, lib, existing)
	} else {
		snaps, err = s.snapshotLocal(ctx, lib)
	}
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
		stat:     Stat{LibraryID: lib.ID, Seen: len(snaps)},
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
		if err := s.processOther(ctx, st, t.snap, t.row); err != nil {
			return st.stat, err
		}
	}
	return st.stat, nil
}

const probeChunkSize = 20

// videoTaskNeedsProbe mirrors the probe condition in processVideo.
func videoTaskNeedsProbe(row *model.ListMediaFilesByLibraryRow, reprobe bool) bool {
	return row == nil || reprobe || !row.ProbedAt.Valid || row.ProbeError.String != ""
}

// prefetchDirect warm-fills the client's direct-URL cache for the next chunk
// of probes with one batched 115 API call. Failures are ignored: probeFile
// then retries per file and records the probe_error.
func (s *Scanner) prefetchDirect(ctx context.Context, lib model.Library, pickcodes []string) {
	if lib.Source != "115" || s.C115 == nil || len(pickcodes) == 0 {
		return
	}
	_, _ = s.C115.DirectURLs(ctx, pickcodes)
}

func snapFromRow(row model.ListMediaFilesByLibraryRow) *snapFile {
	return &snapFile{
		Key:          row.Cid.String,
		CID:          row.Cid.String,
		Pickcode:     row.Pickcode.String,
		ParentCID:    row.ParentCid.String,
		SHA1:         row.Sha1.String,
		RelativePath: row.RelativePath,
		FileName:     row.FileName,
		Size:         row.SizeBytes,
		Kind:         row.FileKind,
		DirParts:     dirPartsOf(row.RelativePath),
	}
}

func dirPartsOf(rel string) []string {
	d := path.Dir(rel)
	if d == "." || d == "/" || d == "" {
		return nil
	}
	return strings.Split(d, "/")
}

func storageChanged(sf *snapFile, row model.ListMediaFilesByLibraryRow) bool {
	if row.FileName != sf.FileName || row.SizeBytes != sf.Size || row.RelativePath != sf.RelativePath {
		return true
	}
	if sf.SHA1 != "" && row.Sha1.String != sf.SHA1 {
		return true
	}
	if row.MtimeNs.Valid && row.MtimeNs.Int64 != sf.MtimeNs {
		return true
	}
	if row.Pickcode.String != sf.Pickcode {
		return true
	}
	return row.ParentCid.String != sf.ParentCID
}

func needsProbeRetry(row model.ListMediaFilesByLibraryRow, now time.Time) bool {
	if !row.ProbedAt.Valid {
		return true
	}
	if row.ProbeError.String == "" {
		return false
	}
	if strings.Contains(row.ProbeError.String, "risk") {
		// Risk-control backoff is enforced by the global limiter; the probe
		// itself never ran, so do not sit out the 24h retry window.
		return true
	}
	t, err := time.Parse(time.RFC3339, row.ProbedAt.String)
	if err != nil {
		return true
	}
	return now.Sub(t) > 24*time.Hour
}

// ---- snapshots -------------------------------------------------------------

func (s *Scanner) snapshotLocal(ctx context.Context, lib model.Library) ([]snapFile, error) {
	root := lib.RootPath.String
	if root == "" {
		return nil, errors.New("scan: local library has no root_path")
	}
	fi, err := os.Stat(root)
	if err != nil {
		// A missing/unmounted root aborts the scan before any write: never
		// mark a whole NAS library as vanished because the mount is offline.
		return nil, fmt.Errorf("scan: root path %s: %w", root, err)
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("scan: root path %s is not a directory", root)
	}
	var out []snapFile
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, "._") || name == ".DS_Store" {
			return nil
		}
		kind := fileKind(name)
		if kind == "" {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		out = append(out, snapFile{
			Key:          rel,
			RelativePath: rel,
			FileName:     name,
			Size:         info.Size(),
			MtimeNs:      info.ModTime().UnixNano(),
			Kind:         kind,
			DirParts:     dirPartsOf(rel),
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan: walk %s: %w", root, err)
	}
	return out, nil
}

func (s *Scanner) snapshot115(ctx context.Context, lib model.Library, existing []model.ListMediaFilesByLibraryRow) ([]snapFile, error) {
	if s.C115 == nil {
		return nil, errors.New("scan: 115 client is not configured")
	}
	rootCID := lib.RootCid.String
	var entries []c115.Entry
	err := s.C115.WalkFiles(ctx, rootCID, func(e c115.Entry) error {
		entries = append(entries, e)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan: list 115 library %s: %w", lib.Name, err)
	}

	dirCache := map[string][]string{}
	if s.SkipProbe {
		// Presence pass: existing rows already tell us parent cid -> folder
		// parts. Only new directories need a /category/get lookup, which keeps
		// the 115 API call count tiny (one WalkFiles call series per library).
		for _, row := range existing {
			if row.ParentCid.Valid && row.ParentCid.String != "" {
				if _, ok := dirCache[row.ParentCid.String]; !ok {
					dirCache[row.ParentCid.String] = dirPartsOf(row.RelativePath)
				}
			}
		}
	}
	dirParts := func(cid string) ([]string, error) {
		if v, ok := dirCache[cid]; ok {
			return v, nil
		}
		name, anc, err := s.C115.CategoryPath(ctx, cid)
		if err != nil {
			return nil, fmt.Errorf("scan: resolve 115 dir %s: %w", cid, err)
		}
		chain := make([]c115.PathNode, 0, len(anc)+1)
		chain = append(chain, anc...)
		chain = append(chain, c115.PathNode{ID: cid, Name: name})
		idx := -1
		for i, n := range chain {
			if n.ID == rootCID {
				idx = i
				break
			}
		}
		var parts []string
		if idx >= 0 {
			for _, n := range chain[idx+1:] {
				parts = append(parts, n.Name)
			}
		}
		dirCache[cid] = parts
		return parts, nil
	}

	out := make([]snapFile, 0, len(entries))
	for _, e := range entries {
		kind := fileKind(e.Name)
		if kind == "" {
			continue
		}
		parts, err := dirParts(e.ParentID)
		if err != nil {
			return nil, err
		}
		rel := e.Name
		if len(parts) > 0 {
			rel = strings.Join(parts, "/") + "/" + e.Name
		}
		out = append(out, snapFile{
			Key:          e.ID,
			CID:          e.ID,
			Pickcode:     e.Pickcode,
			ParentCID:    e.ParentID,
			SHA1:         e.SHA1,
			RelativePath: rel,
			FileName:     e.Name,
			Size:         e.Size,
			Kind:         kind,
			DirParts:     parts,
		})
	}
	return out, nil
}

// ---- processing ------------------------------------------------------------

func (s *Scanner) probeFile(ctx context.Context, lib model.Library, sf *snapFile) (*probe.Profile, string) {
	if lib.Source == "115" {
		if sf.Pickcode == "" {
			return nil, "no pickcode"
		}
		r, err := s.C115.NewRangeReader(ctx, sf.Pickcode)
		if err != nil {
			return nil, errMsg(err)
		}
		p, err := probe.Probe(ctx, probe.Source{R: r, Size: r.Size(), Name: sf.FileName})
		if err != nil {
			return nil, errMsg(err)
		}
		return p, ""
	}
	full := filepath.Join(lib.RootPath.String, filepath.FromSlash(sf.RelativePath))
	f, err := os.Open(full)
	if err != nil {
		return nil, errMsg(err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, errMsg(err)
	}
	p, err := probe.Probe(ctx, probe.Source{R: f, Size: fi.Size(), Name: sf.FileName, LocalPath: full})
	if err != nil {
		return nil, errMsg(err)
	}
	return p, ""
}

func (st *scanState) countProbe(prof *probe.Profile, probeErr string) {
	if prof != nil {
		st.stat.Probed++
		return
	}
	st.stat.ProbeFailed++
	if strings.Contains(probeErr, "risk") {
		st.stat.ProbeRisk++
	}
}

func errMsg(err error) string {
	msg := err.Error()
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return msg
}

func (s *Scanner) processVideo(ctx context.Context, st *scanState, sf *snapFile, row *model.ListMediaFilesByLibraryRow, reprobe bool) error {
	p := naming.Parse(st.lib.Kind, sf.DirParts, sf.FileName)

	var prof *probe.Profile
	var probeErr string
	if !s.SkipProbe && videoTaskNeedsProbe(row, reprobe) {
		prof, probeErr = s.probeFile(ctx, st.lib, sf)
		st.countProbe(prof, probeErr)
	}

	workID, matched, parseErr, epRange, epIDs, err := s.matchWork(ctx, st.lib, p)
	if err != nil {
		return err
	}
	status := "unmatched"
	if matched {
		status = "matched"
		st.stat.Matched++
	} else {
		st.stat.Unmatched++
	}

	var parsedNumber, edition sql.NullString
	if p.Number != "" {
		parsedNumber = ns(p.Number)
	}
	if p.Edition != "" {
		edition = ns(p.Edition)
	}
	parseErrNS := ns(parseErr)
	epRangeNS := ns(epRange)

	st.videoIdx[dirKey(sf.DirParts)+"\x00"+strings.TrimSuffix(sf.FileName, filepath.Ext(sf.FileName))] = videoRef{
		workID:     workID,
		status:     status,
		parseError: parseErr,
		stem:       strings.TrimSuffix(sf.FileName, filepath.Ext(sf.FileName)),
	}

	if row == nil {
		var mtime sql.NullInt64
		if sf.MtimeNs != 0 {
			mtime = sql.NullInt64{Int64: sf.MtimeNs, Valid: true}
		}
		res, err := s.Q.InsertMediaFile(ctx, model.InsertMediaFileParams{
			LibraryID:    st.lib.ID,
			WorkID:       workID,
			FileKind:     "video",
			Cid:          ns(sf.CID),
			Pickcode:     ns(sf.Pickcode),
			ParentCid:    ns(sf.ParentCID),
			MtimeNs:      mtime,
			Sha1:         ns(sf.SHA1),
			SizeBytes:    sf.Size,
			RelativePath: sf.RelativePath,
			FileName:     sf.FileName,
			ParsedNumber: parsedNumber,
			Edition:      edition,
			ParseError:   parseErrNS,
			MatchStatus:  status,
			EpisodeRange: epRangeNS,
			Valid:        1,
			CreatedAt:    s.nowStr(),
			// probe fields filled below via UpdateMediaFileProbe
		})
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		// VR projection is inferred from the file name only for local
		// libraries (the NAS PVR library); 115 JAV libraries carry codes like
		// MUCH-180 / SONE-360 that would false-positive.
		if st.lib.Source == "local" {
			if proj := naming.DetectProjection(sf.FileName); proj != "" {
				_ = s.Q.SetMediaFileProjection(ctx, model.SetMediaFileProjectionParams{Projection: proj, ID: id})
			}
		}
		if !s.SkipProbe {
			if err := s.writeProbe(ctx, id, prof, probeErr); err != nil {
				return err
			}
		}
		if err := s.writeEpisodes(ctx, id, epIDs); err != nil {
			return err
		}
		st.stat.New++
	} else {
		id := row.ID
		if err := s.Q.UpdateMediaFileStorage(ctx, model.UpdateMediaFileStorageParams{
			FileKind:     "video",
			Pickcode:     ns(sf.Pickcode),
			ParentCid:    ns(sf.ParentCID),
			MtimeNs:      nsInt(sf.MtimeNs),
			Sha1:         ns(sf.SHA1),
			SizeBytes:    sf.Size,
			RelativePath: sf.RelativePath,
			FileName:     sf.FileName,
			ID:           id,
		}); err != nil {
			return err
		}
		if err := s.Q.UpdateMediaFileParsed(ctx, model.UpdateMediaFileParsedParams{
			ParsedNumber: parsedNumber,
			Edition:      edition,
			ParseError:   parseErrNS,
			MatchStatus:  status,
			WorkID:       workID,
			EpisodeRange: epRangeNS,
			ID:           id,
		}); err != nil {
			return err
		}
		if row.WorkID.Valid && row.WorkID.Int64 != workID.Int64 {
			if _, err := s.Q.PruneOrphanWork(ctx, row.WorkID.Int64); err != nil {
				return err
			}
		}
		if prof != nil || probeErr != "" {
			if err := s.writeProbe(ctx, id, prof, probeErr); err != nil {
				return err
			}
		}
		if err := s.writeEpisodes(ctx, id, epIDs); err != nil {
			return err
		}
		st.stat.Changed++
	}

	st.processed++
	st.setProgress("videos")
	return nil
}

func (s *Scanner) reprobeRow(ctx context.Context, st *scanState, sf *snapFile, row model.ListMediaFilesByLibraryRow) error {
	prof, probeErr := s.probeFile(ctx, st.lib, sf)
	st.countProbe(prof, probeErr)
	if err := s.writeProbe(ctx, row.ID, prof, probeErr); err != nil {
		return err
	}
	st.processed++
	st.setProgress("probe_retry")
	return nil
}

func (s *Scanner) writeProbe(ctx context.Context, id int64, prof *probe.Profile, probeErr string) error {
	params := model.UpdateMediaFileProbeParams{
		ID:         id,
		ProbeError: ns(probeErr),
		ProbedAt:   ns(s.nowStr()),
	}
	if prof != nil {
		params.Container = ns(prof.Container)
		params.VideoCodec = ns(prof.VideoCodec)
		params.AudioCodec = ns(prof.AudioCodec)
		params.PixelFormat = ns(prof.PixelFormat)
		params.Width = nsInt(int64(prof.Width))
		params.Height = nsInt(int64(prof.Height))
		params.Bitrate = nsInt(prof.Bitrate)
		params.Fps = sql.NullFloat64{Float64: prof.FPS, Valid: prof.FPS > 0}
		params.DurationSec = nsInt(prof.DurationSec)
	}
	if err := s.Q.UpdateMediaFileProbe(ctx, params); err != nil {
		return err
	}
	if prof == nil {
		return nil
	}
	if err := s.Q.DeleteMediaStreams(ctx, id); err != nil {
		return err
	}
	for _, st := range prof.Streams {
		err := s.Q.InsertMediaStream(ctx, model.InsertMediaStreamParams{
			MediaFileID: id,
			Index:       int64(st.Index),
			Kind:        st.Kind,
			Codec:       ns(st.Codec),
			Language:    ns(st.Language),
			Title:       ns(st.Title),
			Channels:    nsInt(int64(st.Channels)),
			IsDefault:   boolInt(st.Default),
			Forced:      boolInt(st.Forced),
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Scanner) writeEpisodes(ctx context.Context, id int64, epIDs []int64) error {
	if err := s.Q.DeleteFileEpisodes(ctx, id); err != nil {
		return err
	}
	for _, ep := range epIDs {
		if err := s.Q.InsertFileEpisode(ctx, model.InsertFileEpisodeParams{MediaFileID: id, EpisodeWorkID: ep}); err != nil {
			return err
		}
	}
	return nil
}

// processOther stores subtitle / audio / nfo side files and links them to the
// sibling video's work (same directory + matching stem prefix).
func (s *Scanner) processOther(ctx context.Context, st *scanState, sf *snapFile, row *model.ListMediaFilesByLibraryRow) error {
	ref, found := s.siblingVideo(st, sf)
	var workID sql.NullInt64
	status := "ignored"
	var parseErr sql.NullString
	if found {
		workID = ref.workID
		status = ref.status
		if ref.parseError != "" {
			parseErr = ns(ref.parseError)
		}
	}
	if row == nil {
		var mtime sql.NullInt64
		if sf.MtimeNs != 0 {
			mtime = sql.NullInt64{Int64: sf.MtimeNs, Valid: true}
		}
		res, err := s.Q.InsertMediaFile(ctx, model.InsertMediaFileParams{
			LibraryID:    st.lib.ID,
			WorkID:       workID,
			FileKind:     sf.Kind,
			Cid:          ns(sf.CID),
			Pickcode:     ns(sf.Pickcode),
			ParentCid:    ns(sf.ParentCID),
			MtimeNs:      mtime,
			Sha1:         ns(sf.SHA1),
			SizeBytes:    sf.Size,
			RelativePath: sf.RelativePath,
			FileName:     sf.FileName,
			ParseError:   parseErr,
			MatchStatus:  status,
			Valid:        1,
			CreatedAt:    s.nowStr(),
		})
		if err != nil {
			return err
		}
		_ = res
		st.stat.New++
		st.stat.NonVideo++
	} else {
		id := row.ID
		if err := s.Q.UpdateMediaFileStorage(ctx, model.UpdateMediaFileStorageParams{
			FileKind:     sf.Kind,
			Pickcode:     ns(sf.Pickcode),
			ParentCid:    ns(sf.ParentCID),
			MtimeNs:      nsInt(sf.MtimeNs),
			Sha1:         ns(sf.SHA1),
			SizeBytes:    sf.Size,
			RelativePath: sf.RelativePath,
			FileName:     sf.FileName,
			ID:           id,
		}); err != nil {
			return err
		}
		if err := s.Q.UpdateMediaFileParsed(ctx, model.UpdateMediaFileParsedParams{
			MatchStatus: status,
			WorkID:      workID,
			ParseError:  parseErr,
			ID:          id,
		}); err != nil {
			return err
		}
		st.stat.Changed++
		st.stat.NonVideo++
	}
	st.processed++
	st.setProgress("files")
	return nil
}

func (s *Scanner) siblingVideo(st *scanState, sf *snapFile) (videoRef, bool) {
	base := strings.TrimSuffix(sf.FileName, filepath.Ext(sf.FileName))
	dk := dirKey(sf.DirParts) + "\x00"
	if ref, ok := st.videoIdx[dk+base]; ok {
		return ref, true
	}
	// subtitle tokens: "video.chi.sdh.srt" -> try "video.chi" -> "video"
	for {
		i := strings.LastIndex(base, ".")
		if i <= 0 {
			break
		}
		base = base[:i]
		if ref, ok := st.videoIdx[dk+base]; ok {
			return ref, true
		}
	}
	return videoRef{}, false
}

// ---- matching --------------------------------------------------------------

func (s *Scanner) matchWork(ctx context.Context, lib model.Library, p naming.Parsed) (workID sql.NullInt64, matched bool, parseErr, epRange string, epIDs []int64, err error) {
	switch p.Kind {
	case naming.KindJAV:
		if p.Number != "" {
			w, err := s.Q.GetWorkByJAVNumber(ctx, ns(p.Number))
			if errors.Is(err, sql.ErrNoRows) {
				fam := sql.NullString{}
				switch p.Family {
				case "fc2":
					fam = ns("fc2")
				case "western":
					fam = ns("western")
				case "amateur":
					fam = ns("amateur")
				case "uncensored":
					fam = ns("uncensored")
				}
				decoded := int64(0)
				if p.Edition == "leaked" || p.Edition == "uncensored" {
					decoded = 1
				}
				res, err := s.Q.CreateWork(ctx, model.CreateWorkParams{
					Kind:          "jav",
					JavNumber:     ns(p.Number),
					Title:         p.Number,
					ReleaseFamily: fam,
					IsDecoded:     decoded,
					Region:        lib.Region,
					CreatedAt:     s.nowStr(),
					UpdatedAt:     s.nowStr(),
				})
				if err != nil {
					return sql.NullInt64{}, false, "", "", nil, err
				}
				id, err := res.LastInsertId()
				if err != nil {
					return sql.NullInt64{}, false, "", "", nil, err
				}
				return sql.NullInt64{Int64: id, Valid: true}, true, "", "", nil, nil
			}
			if err != nil {
				return sql.NullInt64{}, false, "", "", nil, err
			}
			return sql.NullInt64{Int64: w.ID, Valid: true}, true, "", "", nil, nil
		}
		if p.Family == "western" && p.TitleGuess != "" {
			w, err := s.Q.FindWesternWorkByTitle(ctx, p.TitleGuess)
			if errors.Is(err, sql.ErrNoRows) {
				res, err := s.Q.CreateWork(ctx, model.CreateWorkParams{
					Kind:          "jav",
					Title:         p.TitleGuess,
					ReleaseFamily: ns("western"),
					Region:        lib.Region,
					CreatedAt:     s.nowStr(),
					UpdatedAt:     s.nowStr(),
				})
				if err != nil {
					return sql.NullInt64{}, false, "", "", nil, err
				}
				id, err := res.LastInsertId()
				if err != nil {
					return sql.NullInt64{}, false, "", "", nil, err
				}
				return sql.NullInt64{Int64: id, Valid: true}, true, "", "", nil, nil
			}
			if err != nil {
				return sql.NullInt64{}, false, "", "", nil, err
			}
			return sql.NullInt64{Int64: w.ID, Valid: true}, true, "", "", nil, nil
		}
		pe := p.Error
		if pe == "" {
			pe = naming.ErrNoNumber
		}
		return sql.NullInt64{}, false, pe, "", nil, nil

	case naming.KindEpisode:
		seriesID, err := s.ensureWork(ctx, "series", p.SeriesTitle, int64(p.Year), "", "series", lib.Region)
		if err != nil {
			return sql.NullInt64{}, false, "", "", nil, err
		}
		se, err := s.Q.GetSeason(ctx, model.GetSeasonParams{SeriesID: seriesID, SeasonNumber: int64(p.Season)})
		var seasonID int64
		if errors.Is(err, sql.ErrNoRows) {
			res, err := s.Q.CreateSeason(ctx, model.CreateSeasonParams{SeriesID: seriesID, SeasonNumber: int64(p.Season)})
			if err != nil {
				return sql.NullInt64{}, false, "", "", nil, err
			}
			seasonID, err = res.LastInsertId()
			if err != nil {
				return sql.NullInt64{}, false, "", "", nil, err
			}
		} else if err != nil {
			return sql.NullInt64{}, false, "", "", nil, err
		} else {
			seasonID = se.ID
		}

		end := p.Episode
		if p.EpisodeEnd > end {
			end = p.EpisodeEnd
		}
		for ep := p.Episode; ep <= end; ep++ {
			w, err := s.Q.GetEpisodeWork(ctx, model.GetEpisodeWorkParams{
				SeriesID:      sql.NullInt64{Int64: seriesID, Valid: true},
				SeasonID:      sql.NullInt64{Int64: seasonID, Valid: true},
				EpisodeNumber: sql.NullInt64{Int64: int64(ep), Valid: true},
			})
			if errors.Is(err, sql.ErrNoRows) {
				res, err := s.Q.CreateEpisodeWork(ctx, model.CreateEpisodeWorkParams{
					Title:         fmt.Sprintf("第%d集", ep),
					SeriesID:      sql.NullInt64{Int64: seriesID, Valid: true},
					SeasonID:      sql.NullInt64{Int64: seasonID, Valid: true},
					EpisodeNumber: sql.NullInt64{Int64: int64(ep), Valid: true},
					CreatedAt:     s.nowStr(),
					UpdatedAt:     s.nowStr(),
				})
				if err != nil {
					return sql.NullInt64{}, false, "", "", nil, err
				}
				id, err := res.LastInsertId()
				if err != nil {
					return sql.NullInt64{}, false, "", "", nil, err
				}
				epIDs = append(epIDs, id)
			} else if err != nil {
				return sql.NullInt64{}, false, "", "", nil, err
			} else {
				epIDs = append(epIDs, w.ID)
			}
		}
		if len(epIDs) > 1 {
			eps := make([]int, 0, len(epIDs))
			for ep := p.Episode; ep <= end; ep++ {
				eps = append(eps, ep)
			}
			b, _ := json.Marshal(eps)
			epRange = string(b)
		}
		return sql.NullInt64{Int64: epIDs[0], Valid: true}, true, "", epRange, epIDs, nil

	case naming.KindMovie:
		if p.TitleGuess == "" {
			return sql.NullInt64{}, false, naming.ErrParse, "", nil, nil
		}
		id, err := s.ensureWork(ctx, "movie", p.TitleGuess, int64(p.Year), "", "title", lib.Region)
		if err != nil {
			return sql.NullInt64{}, false, "", "", nil, err
		}
		return sql.NullInt64{Int64: id, Valid: true}, true, "", "", nil, nil
	}
	pe := p.Error
	if pe == "" {
		pe = naming.ErrParse
	}
	return sql.NullInt64{}, false, pe, "", nil, nil
}

// ensureWork finds a work by (kind, title[, year]) and creates it if missing.
// mode "series" tries title+year first, then title only (a file may or may not
// carry the year in its name); mode "title" matches title+year strictly
// (year 0 = unknown).
func (s *Scanner) ensureWork(ctx context.Context, kind, title string, year int64, family, mode, region string) (int64, error) {
	yearParam := sql.NullInt64{Int64: year, Valid: true}
	findExact := func() (model.Work, error) {
		return s.Q.FindWorkByKindTitleYear(ctx, model.FindWorkByKindTitleYearParams{Kind: kind, Title: title, Year: yearParam})
	}
	findTitleOnly := func() (model.Work, error) {
		return s.Q.FindWorkByKindTitle(ctx, model.FindWorkByKindTitleParams{Kind: kind, Title: title})
	}

	try := func(find func() (model.Work, error)) (int64, bool, error) {
		w, err := find()
		if err == nil {
			return w.ID, true, nil
		}
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, nil
		}
		return 0, false, err
	}

	if mode == "series" {
		if year > 0 {
			if id, ok, err := try(findExact); err != nil || ok {
				return id, err
			}
		}
		if id, ok, err := try(findTitleOnly); err != nil || ok {
			return id, err
		}
	} else if year > 0 {
		if id, ok, err := try(findExact); err != nil || ok {
			return id, err
		}
	} else {
		if id, ok, err := try(findTitleOnly); err != nil || ok {
			return id, err
		}
	}

	params := model.CreateWorkParams{
		Kind:      kind,
		Title:     title,
		Region:    region,
		CreatedAt: s.nowStr(),
		UpdatedAt: s.nowStr(),
	}
	if year > 0 {
		params.Year = sql.NullInt64{Int64: year, Valid: true}
	}
	if family != "" && family != "series" {
		params.ReleaseFamily = ns(family)
	}
	res, err := s.Q.CreateWork(ctx, params)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ---- sql.Null helpers ------------------------------------------------------

func ns(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

func nsInt(v int64) sql.NullInt64 {
	if v == 0 {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: v, Valid: true}
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// ---- move / rename continuity ---------------------------------------------

// rowFromMediaFile projects a full media_file row onto the shape the scan
// pipeline works with (the column list of ListMediaFilesByLibrary).
func rowFromMediaFile(f model.MediaFile) model.ListMediaFilesByLibraryRow {
	return model.ListMediaFilesByLibraryRow{
		ID: f.ID, LibraryID: f.LibraryID, WorkID: f.WorkID, FileKind: f.FileKind,
		Cid: f.Cid, Pickcode: f.Pickcode, ParentCid: f.ParentCid, MtimeNs: f.MtimeNs,
		Sha1: f.Sha1, SizeBytes: f.SizeBytes, RelativePath: f.RelativePath, FileName: f.FileName,
		ParsedNumber: f.ParsedNumber, Edition: f.Edition, ParseError: f.ParseError,
		MatchStatus: f.MatchStatus, EpisodeRange: f.EpisodeRange, Valid: f.Valid,
		ProbedAt: f.ProbedAt, ProbeError: f.ProbeError,
	}
}

// RematchFile re-parses one existing media_file after its name or location
// changed: the same naming + work matching a scan runs, without probing.
// When the file lands on another work and the old work is left without valid
// files, the old work is pruned.
func (s *Scanner) RematchFile(ctx context.Context, lib model.Library, fileID int64) error {
	f, err := s.Q.GetMediaFile(ctx, fileID)
	if err != nil {
		return err
	}
	return s.rematchRow(ctx, lib, rowFromMediaFile(f))
}

func (s *Scanner) rematchRow(ctx context.Context, lib model.Library, row model.ListMediaFilesByLibraryRow) error {
	p := naming.Parse(lib.Kind, dirPartsOf(row.RelativePath), row.FileName)
	workID, matched, parseErr, epRange, epIDs, err := s.matchWork(ctx, lib, p)
	if err != nil {
		return err
	}
	status := "unmatched"
	if matched {
		status = "matched"
	}
	var parsedNumber, edition sql.NullString
	if p.Number != "" {
		parsedNumber = ns(p.Number)
	}
	if p.Edition != "" {
		edition = ns(p.Edition)
	}
	if err := s.Q.UpdateMediaFileParsed(ctx, model.UpdateMediaFileParsedParams{
		ParsedNumber: parsedNumber,
		Edition:      edition,
		ParseError:   ns(parseErr),
		MatchStatus:  status,
		WorkID:       workID,
		EpisodeRange: ns(epRange),
		ID:           row.ID,
	}); err != nil {
		return err
	}
	if err := s.writeEpisodes(ctx, row.ID, epIDs); err != nil {
		return err
	}
	if row.WorkID.Valid && row.WorkID.Int64 != workID.Int64 {
		if _, err := s.Q.PruneOrphanWork(ctx, row.WorkID.Int64); err != nil {
			return err
		}
	}
	return nil
}

// confirmVanished115 checks every vanished 115 row against the source before
// it is marked invalid. A 115 listing can miss a file it still serves, so a
// row only counts as gone when its folder is gone or get_info says not-found
// (any other error leaves the row valid). A file that now sits in another
// Vela library is relocated instead — a move keeps the record.
func (s *Scanner) confirmVanished115(ctx context.Context, st *scanState, rows []model.ListMediaFilesByLibraryRow) ([]model.ListMediaFilesByLibraryRow, error) {
	var libs []model.Library
	libsLoaded := false
	dirAlive := map[string]bool{}
	parentAlive := func(cid string) bool {
		if v, ok := dirAlive[cid]; ok {
			return v
		}
		alive := true
		if cid != "" {
			if _, _, err := s.C115.CategoryPath(ctx, cid); err != nil && c115.IsKind(err, c115.KindNotFound) {
				alive = false
			}
		}
		dirAlive[cid] = alive
		return alive
	}
	var gone []model.ListMediaFilesByLibraryRow
	for _, row := range rows {
		cid := row.Cid.String
		if cid == "" {
			gone = append(gone, row)
			continue
		}
		if pid := row.ParentCid.String; pid != "" && !parentAlive(pid) {
			gone = append(gone, row)
			continue
		}
		entry, err := s.C115.GetFileByID(ctx, cid)
		if err != nil {
			if c115.IsKind(err, c115.KindNotFound) {
				gone = append(gone, row)
			}
			continue
		}
		if entry == nil || entry.ParentID == row.ParentCid.String {
			continue
		}
		if !libsLoaded {
			var lerr error
			libs, lerr = s.Q.ListLibraries(ctx)
			if lerr != nil {
				return nil, lerr
			}
			libsLoaded = true
		}
		moved, merr := s.relocate115Row(ctx, st, row, entry, libs)
		if merr != nil {
			return nil, merr
		}
		if !moved {
			gone = append(gone, row)
		}
	}
	return gone, nil
}

// relocate115Row follows a file that 115 moved out of this library: when its
// new parent chain sits under another Vela library root the media_file row
// moves there (library_id, parent_cid, relative_path) and is re-parsed for
// that library's kind. Returns false when the new place belongs to no Vela
// library (the file left the library for good).
func (s *Scanner) relocate115Row(ctx context.Context, st *scanState, row model.ListMediaFilesByLibraryRow, entry *c115.Entry, libs []model.Library) (bool, error) {
	parent := entry.ParentID
	if parent == "" {
		return false, nil
	}
	name, anc, err := s.C115.CategoryPath(ctx, parent)
	if err != nil || name == "" {
		return false, nil
	}
	chain := make([]c115.PathNode, 0, len(anc)+1)
	chain = append(chain, anc...)
	chain = append(chain, c115.PathNode{ID: parent, Name: name})
	for i, n := range chain {
		var target *model.Library
		for j := range libs {
			if libs[j].Source == "115" && libs[j].ID != st.lib.ID && libs[j].RootCid.String != "" && libs[j].RootCid.String == n.ID {
				target = &libs[j]
				break
			}
		}
		if target == nil {
			continue
		}
		parts := make([]string, 0, len(chain)-i-1)
		for _, p := range chain[i+1:] {
			parts = append(parts, p.Name)
		}
		rel := entry.Name
		if len(parts) > 0 {
			rel = strings.Join(parts, "/") + "/" + entry.Name
		}
		if err := s.Q.UpdateMediaFileLocation(ctx, model.UpdateMediaFileLocationParams{
			LibraryID: target.ID, ParentCid: ns(parent), RelativePath: rel, FileName: entry.Name, ID: row.ID,
		}); err != nil {
			return false, err
		}
		moved := row
		moved.LibraryID = target.ID
		moved.ParentCid = ns(parent)
		moved.RelativePath = rel
		moved.FileName = entry.Name
		if err := s.rematchRow(ctx, *target, moved); err != nil {
			return false, err
		}
		st.stat.Moved++
		return true, nil
	}
	return false, nil
}
