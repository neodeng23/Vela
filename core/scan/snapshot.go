package scan

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/c115"
	"github.com/neodeng23/Vela/core/model"
)

const probeChunkSize = 20

// localProbeTimeout is the default bound on the pre-walk open probe of a
// local library root. A network volume that does not answer an open within
// this window is either unresponsive or blocked on a macOS TCC "Network
// Volumes" prompt; either way the scan must not enter WalkDir. Tests shorten
// it through Scanner.LocalProbeTimeout.
const localProbeTimeout = 5 * time.Second

// errLocalProbeTimeout is wrapped with the root path by probeLocalRoot.
var errLocalProbeTimeout = errors.New("open probe timed out (mount unresponsive, or vela-server lacks the macOS \"Network Volumes\" permission: System Settings → Privacy & Security → Files and Folders)")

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

// ProbeLocalRoot runs the same open+readdir probe the local scanner runs
// before walking a root. The server calls it at startup so macOS raises its
// "allow access to network volumes" (TCC) prompt when vela-server launches
// instead of the first time a PVR video is played.
func (s *Scanner) ProbeLocalRoot(root string) error { return s.probeLocalRoot(root) }

// probeLocalRoot performs the real open+readdir that os.Stat cannot stand in
// for. It runs in its own goroutine so a blocked open is left behind on
// timeout instead of taking the scan with it; the abandoned goroutine holds
// nothing but the pending syscall.
func (s *Scanner) probeLocalRoot(root string) error {
	openDir := s.openDir
	if openDir == nil {
		openDir = os.Open
	}
	done := make(chan error, 1)
	go func() {
		f, err := openDir(root)
		if err != nil {
			done <- err
			return
		}
		_, err = f.Readdirnames(1)
		closeErr := f.Close()
		if errors.Is(err, io.EOF) {
			// An empty directory is a readable directory.
			err = nil
		}
		if err == nil {
			err = closeErr
		}
		done <- err
	}()
	timer := time.NewTimer(localProbeTimeout)
	defer timer.Stop()
	if s.LocalProbeTimeout > 0 {
		timer.Reset(s.LocalProbeTimeout)
	}
	select {
	case err := <-done:
		return err
	case <-timer.C:
		return errLocalProbeTimeout
	}
}

func (s *Scanner) snapshotLocal(ctx context.Context, lib model.Library, progress func(Progress)) ([]snapFile, error) {
	root := lib.RootPath.String
	if root == "" {
		return nil, errors.New("scan: local library has no root_path")
	}
	if progress != nil {
		progress(Progress{Phase: "listing", Done: 0, Total: 0})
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
	// os.Stat takes a kernel fast path and answers even when a real open on
	// the same directory would block forever (TCC prompt, dead mount). Prove
	// the root is actually readable before WalkDir opens it: a probe that
	// hangs is abandoned after localProbeTimeout and the scan aborts here, so
	// this process never becomes the one stuck in the syscall.
	if err := s.probeLocalRoot(root); err != nil {
		return nil, fmt.Errorf("scan: root path %s: %w", root, err)
	}
	var out []snapFile
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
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
		if progress != nil && len(out)%200 == 0 {
			progress(Progress{Phase: "listing", Done: len(out), Total: 0})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan: walk %s: %w", root, err)
	}
	if progress != nil {
		progress(Progress{Phase: "listing", Done: len(out), Total: 0})
	}
	return out, nil
}

func (s *Scanner) snapshot115(ctx context.Context, lib model.Library, existing []model.ListMediaFilesByLibraryRow, progress func(Progress)) ([]snapFile, error) {
	if s.C115 == nil {
		return nil, errors.New("scan: 115 client is not configured")
	}
	rootCID := lib.RootCid.String
	var entries []c115.Entry
	err := s.C115.WalkFiles(ctx, rootCID, func(e c115.Entry) error {
		entries = append(entries, e)
		return nil
	}, func(offset, total int) {
		if progress != nil {
			progress(Progress{Phase: "listing", Done: offset, Total: total})
		}
	})
	if err != nil {
		return nil, fmt.Errorf("scan: list 115 library %s: %w", lib.Name, err)
	}

	// Existing rows already tell us parent cid -> folder parts. Seed the cache
	// for every scan (not only presence-only scans): otherwise a normal scan
	// resolves every known folder again via /category/get, which on a
	// 298-folder 115 library costs ~14 minutes under the 115 limiter. Only
	// genuinely new folders need a network lookup.
	dirCache := map[string][]string{}
	for _, row := range existing {
		if row.ParentCid.Valid && row.ParentCid.String != "" {
			if _, ok := dirCache[row.ParentCid.String]; !ok {
				dirCache[row.ParentCid.String] = dirPartsOf(row.RelativePath)
			}
		}
	}
	resolveDir := func(cid string) error {
		if _, ok := dirCache[cid]; ok {
			return nil
		}
		name, anc, err := s.C115.CategoryPath(ctx, cid)
		if err != nil {
			return fmt.Errorf("scan: resolve 115 dir %s: %w", cid, err)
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
		return nil
	}

	type listedFile struct {
		entry c115.Entry
		kind  string
	}
	relevant := make([]listedFile, 0, len(entries))
	var pendingDirs []string
	seenDir := map[string]bool{}
	for _, e := range entries {
		kind := fileKind(e.Name)
		if kind == "" {
			continue
		}
		relevant = append(relevant, listedFile{entry: e, kind: kind})
		if _, ok := dirCache[e.ParentID]; !ok && !seenDir[e.ParentID] {
			seenDir[e.ParentID] = true
			pendingDirs = append(pendingDirs, e.ParentID)
		}
	}
	if len(pendingDirs) > 0 && progress != nil {
		progress(Progress{Phase: "dirs", Done: 0, Total: len(pendingDirs)})
	}
	for i, cid := range pendingDirs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := resolveDir(cid); err != nil {
			return nil, err
		}
		if progress != nil {
			progress(Progress{Phase: "dirs", Done: i + 1, Total: len(pendingDirs)})
		}
	}

	out := make([]snapFile, 0, len(relevant))
	for _, f := range relevant {
		e := f.entry
		parts := dirCache[e.ParentID]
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
			Kind:         f.kind,
			DirParts:     parts,
		})
	}
	return out, nil
}

// ---- processing ------------------------------------------------------------
