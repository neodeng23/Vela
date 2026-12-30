package scan

import (
	"context"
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
)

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
