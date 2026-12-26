package scan

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/probe"
)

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
