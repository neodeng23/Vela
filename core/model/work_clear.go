package model

import (
	"context"
	"database/sql"
	"encoding/json"
)

// ClearWorkScrape wipes a work's scraped text info in one transaction: the
// scrape-managed metadata columns (title is set to the caller's fallback
// title), credits, tags (user tags included), scrape records and field
// owners. Running it as a single transaction matters: if scrape_record
// survived a half-failed clear the work would look "already scraped" to a
// library rescrape and never be picked up again automatically.
//
// Files, play progress, user dims and images are untouched — the cover has
// its own DeleteWorkCover.
func ClearWorkScrape(ctx context.Context, db *sql.DB, workID int64, title string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := New(tx)
	if err := q.ClearWorkScrapeFields(ctx, ClearWorkScrapeFieldsParams{
		Title: title, UpdatedAt: Now(), ID: workID,
	}); err != nil {
		return err
	}
	if err := q.DeleteWorkPersons(ctx, workID); err != nil {
		return err
	}
	if err := q.DeleteWorkTags(ctx, workID); err != nil {
		return err
	}
	if err := q.DeleteScrapeRecordsByWork(ctx, workID); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteWorkCover removes the given image rows (a work's poster, backdrop and
// stills) and drops the "cover" field owner in one transaction, so a failed
// delete can never leave the work with only some of its images gone. The
// caller removes the files from disk after this returns nil: the filesystem
// is not part of the transaction, and a leftover file is far cheaper than a
// row pointing at a deleted file.
func DeleteWorkCover(ctx context.Context, db *sql.DB, workID int64, imageIDs []int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := New(tx)
	for _, id := range imageIDs {
		if err := q.DeleteImageByID(ctx, id); err != nil {
			return err
		}
	}
	w, err := q.GetWork(ctx, workID)
	if err != nil {
		return err
	}
	owners := map[string]string{}
	if w.FieldOwners != "" {
		_ = json.Unmarshal([]byte(w.FieldOwners), &owners)
	}
	if _, ok := owners["cover"]; ok {
		delete(owners, "cover")
		enc, err := json.Marshal(owners)
		if err != nil {
			return err
		}
		if err := q.SetWorkFieldOwners(ctx, SetWorkFieldOwnersParams{
			FieldOwners: string(enc), UpdatedAt: Now(), ID: workID,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}
