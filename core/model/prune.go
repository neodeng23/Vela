package model

import (
	"context"
	"database/sql"
	"errors"
)

// PruneOrphanWork deletes workID once no valid media_file points at it
// anymore: its dead media_file rows go first, then the work itself (tags,
// cast, images, scrape records and play progress follow via ON DELETE
// CASCADE). A work exists exactly as long as it still has a valid file — a
// deleted file therefore takes its record with it instead of leaving an
// orphan work behind.
//
// Episodes prune like any other work; a series is pruned once its last
// episode is gone. It returns true when a work row was deleted.
func (q *Queries) PruneOrphanWork(ctx context.Context, workID int64) (bool, error) {
	if workID <= 0 {
		return false, nil
	}
	w, err := q.GetWork(ctx, workID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	valid, err := q.CountValidMediaFilesByWork(ctx, sql.NullInt64{Int64: workID, Valid: true})
	if err != nil {
		return false, err
	}
	if valid > 0 {
		return false, nil
	}
	if w.Kind == "series" {
		eps, err := q.ListEpisodesBySeries(ctx, sql.NullInt64{Int64: workID, Valid: true})
		if err != nil {
			return false, err
		}
		if len(eps) > 0 {
			return false, nil
		}
	}
	if err := q.DeleteMediaFilesByWork(ctx, sql.NullInt64{Int64: workID, Valid: true}); err != nil {
		return false, err
	}
	if err := q.DeleteWork(ctx, workID); err != nil {
		return false, err
	}
	if w.Kind == "episode" && w.SeriesID.Valid {
		// The last episode takes its series with it.
		if _, err := q.PruneOrphanWork(ctx, w.SeriesID.Int64); err != nil {
			return true, err
		}
	}
	return true, nil
}
