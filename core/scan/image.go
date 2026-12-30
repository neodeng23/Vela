package scan

import (
	"context"
	"database/sql"
	"path/filepath"

	"github.com/neodeng23/Vela/core/imageinfo"
	"github.com/neodeng23/Vela/core/model"
)

// processImage stores one image file as a file-level media item: no work row,
// no naming parse, match_status=ignored so it never shows as an unmatched
// video. Local dimensions are read from the image header for card framing.
func (s *Scanner) processImage(ctx context.Context, st *scanState, sf *snapFile, row *model.ListMediaFilesByLibraryRow) error {
	var width, height int64
	if st.lib.Source == "local" {
		full := filepath.Join(st.lib.RootPath.String, filepath.FromSlash(sf.RelativePath))
		if w, h, err := imageinfo.FromFile(full); err == nil && w > 0 && h > 0 {
			width, height = int64(w), int64(h)
		}
	}
	var id int64
	if row == nil {
		var mtime sql.NullInt64
		if sf.MtimeNs != 0 {
			mtime = sql.NullInt64{Int64: sf.MtimeNs, Valid: true}
		}
		res, err := s.Q.InsertMediaFile(ctx, model.InsertMediaFileParams{
			LibraryID:    st.lib.ID,
			WorkID:       sql.NullInt64{},
			FileKind:     "image",
			Cid:          ns(sf.CID),
			Pickcode:     ns(sf.Pickcode),
			ParentCid:    ns(sf.ParentCID),
			MtimeNs:      mtime,
			Sha1:         ns(sf.SHA1),
			SizeBytes:    sf.Size,
			RelativePath: sf.RelativePath,
			FileName:     sf.FileName,
			MatchStatus:  "ignored",
			Valid:        1,
			CreatedAt:    s.nowStr(),
		})
		if err != nil {
			return err
		}
		gotID, err := res.LastInsertId()
		if err != nil {
			return err
		}
		id = gotID
		st.stat.New++
	} else {
		id = row.ID
		if err := s.Q.UpdateMediaFileStorage(ctx, model.UpdateMediaFileStorageParams{
			FileKind:     "image",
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
			MatchStatus: "ignored",
			WorkID:      sql.NullInt64{},
			ID:          id,
		}); err != nil {
			return err
		}
		if row.WorkID.Valid {
			if _, err := s.Q.PruneOrphanWork(ctx, row.WorkID.Int64); err != nil {
				return err
			}
		}
		st.stat.Changed++
	}
	if width > 0 && height > 0 {
		if err := s.Q.UpdateMediaFileProbe(ctx, model.UpdateMediaFileProbeParams{
			Width:    nsInt(width),
			Height:   nsInt(height),
			ProbedAt: ns(s.nowStr()),
			ID:       id,
		}); err != nil {
			return err
		}
	}
	st.stat.NonVideo++
	st.processed++
	st.setProgress("files")
	return nil
}
