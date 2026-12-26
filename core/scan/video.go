package scan

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/naming"
	"github.com/neodeng23/Vela/core/probe"
)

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
