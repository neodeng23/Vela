package scan

import (
	"context"
	"database/sql"
	"strings"

	"github.com/neodeng23/Vela/core/c115"
	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/naming"
)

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
	if row.FileKind == "image" {
		// Image files are file-level items: moves/renames keep them ignored and
		// detached from works; nothing to parse or match.
		return nil
	}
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
	for i, row := range rows {
		report := func() {
			if st.progress != nil {
				st.progress(Progress{Phase: "confirming", Done: i + 1, Total: len(rows)})
			}
		}
		cid := row.Cid.String
		if cid == "" {
			gone = append(gone, row)
			report()
			continue
		}
		if pid := row.ParentCid.String; pid != "" && !parentAlive(pid) {
			gone = append(gone, row)
			report()
			continue
		}
		entry, err := s.C115.GetFileByID(ctx, cid)
		if err != nil {
			if c115.IsKind(err, c115.KindNotFound) {
				gone = append(gone, row)
			}
			report()
			continue
		}
		if entry == nil || entry.ParentID == row.ParentCid.String {
			report()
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
		report()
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
