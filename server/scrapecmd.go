package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/neodeng23/Vela/core/scrape"
)

// runScrape is the CLI entry for metadata scraping:
//
//	vela-server scrape work <work_id> [work_id...]
//	vela-server scrape url <work_id> <javdb|javbus work-page URL>
//	vela-server scrape lib <library_id> [--kind movie|jav|...] [--limit N]
func runScrape(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: vela-server scrape work <id>... | scrape url <id> <url> | scrape lib <library_id> [--kind K] [--limit N]")
	}
	db, q, err := openModel()
	if err != nil {
		return err
	}
	defer db.Close()
	dir := defaultDataDir()
	svc := scrape.NewService(q, db, dir)

	switch args[0] {
	case "work":
		if len(args) < 2 {
			return fmt.Errorf("usage: vela-server scrape work <work_id>...")
		}
		rc := 0
		for _, a := range args[1:] {
			id, err := strconv.ParseInt(a, 10, 64)
			if err != nil {
				return fmt.Errorf("invalid work id %q", a)
			}
			res, err := svc.Scrape(ctx, id)
			if err != nil {
				fmt.Printf("work %d ERROR %v\n", id, err)
				rc = 1
				continue
			}
			b, _ := json.Marshal(res)
			fmt.Printf("%s\n", b)
			if res.Status == "not_found" {
				rc = 1
			}
		}
		if rc != 0 {
			return fmt.Errorf("some works were not scraped")
		}
		return nil
	case "url":
		if len(args) < 3 {
			return fmt.Errorf("usage: vela-server scrape url <work_id> <url>")
		}
		id, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil {
			return fmt.Errorf("invalid work id %q", args[1])
		}
		res, err := svc.ScrapeURL(ctx, id, args[2])
		if errors.Is(err, scrape.ErrUnsupportedURL) {
			return fmt.Errorf("unsupported url: only javdb.com and javbus.com work pages")
		}
		if err != nil {
			return err
		}
		b, _ := json.Marshal(res)
		fmt.Printf("%s\n", b)
		if res.Status != "ok" {
			return fmt.Errorf("link scrape status %s", res.Status)
		}
		return nil
	case "lib":
		if len(args) < 2 {
			return fmt.Errorf("usage: vela-server scrape lib <library_id> [--kind K] [--limit N]")
		}
		libID, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil {
			return fmt.Errorf("invalid library id %q", args[1])
		}
		kind := ""
		limit := 20
		for i := 2; i < len(args); i++ {
			switch args[i] {
			case "--kind":
				i++
				if i < len(args) {
					kind = args[i]
				}
			case "--limit":
				i++
				if i < len(args) {
					if n, err := strconv.Atoi(args[i]); err == nil && n > 0 {
						limit = n
					}
				}
			default:
				return fmt.Errorf("unknown flag %q", args[i])
			}
		}
		qry := `SELECT DISTINCT w.id FROM work w JOIN media_file mf ON mf.work_id = w.id
		        WHERE mf.library_id = ? AND mf.valid = 1 AND w.kind IN ('movie', 'series', 'jav')`
		qargs := []any{libID}
		if kind != "" {
			qry += " AND w.kind = ?"
			qargs = append(qargs, kind)
		}
		qry += " ORDER BY w.id LIMIT ?"
		qargs = append(qargs, limit)
		rows, err := db.QueryContext(ctx, qry, qargs...)
		if err != nil {
			return err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		rc := 0
		for _, id := range ids {
			res, err := svc.Scrape(ctx, id)
			if err != nil {
				fmt.Printf("work %d ERROR %v\n", id, err)
				rc = 1
				continue
			}
			b, _ := json.Marshal(res)
			fmt.Printf("%s\n", b)
			if res.Status != "ok" || !strings.Contains(string(b), `"status":"ok"`) {
				rc = 1
			}
		}
		if rc != 0 {
			return fmt.Errorf("some works were not scraped")
		}
		return nil
	}
	return fmt.Errorf("unknown scrape subcommand %q", args[0])
}
