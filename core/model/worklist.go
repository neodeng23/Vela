package model

import (
	"fmt"
	"strings"
)

// workSortKeys lists the sort keys accepted by GET /api/works, in the order
// the UI offers them. Anything else falls back to "recent".
var workSortKeys = []string{"recent", "added", "release", "title", "year", "rating", "duration", "watched", "climax", "played", "random"}

// WorkSortKeys returns the supported sort keys (copy; callers may keep it).
func WorkSortKeys() []string {
	out := make([]string, len(workSortKeys))
	copy(out, workSortKeys)
	return out
}

// WorkListQuery is the typed filter + sort for the works list
// (GET /api/works). The server only parses query parameters into this struct;
// every SQL fragment lives here so the sort/filter semantics have exactly one
// definition.
type WorkListQuery struct {
	LibraryIDs    []int64
	Kind          string
	Search        string
	PersonID      int64
	TagIDs        []int64
	Category      string
	Region        string
	ReleaseFamily string
	YearMin       int
	YearMax       int
	RatingMin     float64
	RatingMax     float64
	Maker         string
	SeriesName    string
	Favorite      string // "", "1" (favorited), "0" (not favorited)
	Watched       string // "", "1", "0"
	PlayCheck     string // "", "1" (any valid file flagged bad)
	UserRatingMin int
	Sort          string
	Asc           bool
	Seed          int64
}

// Where renders the WHERE clause (without the leading "WHERE") and its args.
func (q WorkListQuery) Where() (string, []any) {
	where := []string{"1=1"}
	var args []any
	if len(q.LibraryIDs) > 0 {
		marks := strings.TrimSuffix(strings.Repeat("?,", len(q.LibraryIDs)), ",")
		// IN (subquery) is materialised once by SQLite. A correlated EXISTS
		// re-ran the media_file probe for every work row, which cost ~0.6s per
		// request on the 5k-work J library and made library switching slow.
		where = append(where, "(w.id IN (SELECT mf.work_id FROM media_file mf WHERE mf.valid = 1 AND mf.library_id IN ("+marks+")) OR (w.kind = 'series' AND w.id IN (SELECT ew.series_id FROM work ew JOIN media_file mf ON mf.work_id = ew.id AND mf.valid = 1 AND mf.library_id IN ("+marks+") WHERE ew.series_id IS NOT NULL)))")
		for _, id := range q.LibraryIDs {
			args = append(args, id)
		}
		for _, id := range q.LibraryIDs {
			args = append(args, id)
		}
	}
	if q.Kind != "" {
		where = append(where, "w.kind = ?")
		args = append(args, q.Kind)
	} else {
		// Episodes are shown inside their series page, never as standalone cards.
		where = append(where, "w.kind != 'episode'")
	}
	if q.Search != "" {
		// 搜索覆盖 标题 / 番号 / 演员名（含别名）/ 标签名：内容页搜索框和搜索页
		// 的占位文案都写着能搜演员，只比 title 时搜「佐山爱」一条都没有。
		like := "%" + q.Search + "%"
		where = append(where, `(w.title LIKE ? OR COALESCE(w.jav_number, '') LIKE ?
   OR w.id IN (SELECT wp.work_id FROM work_person wp JOIN person p ON p.id = wp.person_id
               LEFT JOIN person_alias pa ON pa.person_id = p.id
               WHERE p.name LIKE ? OR pa.alias LIKE ?)
   OR w.id IN (SELECT wt.work_id FROM work_tag wt JOIN tag tg ON tg.id = wt.tag_id WHERE tg.name LIKE ?))`)
		args = append(args, like, like, like, like, like)
	}
	if q.PersonID > 0 {
		where = append(where, "w.id IN (SELECT wp.work_id FROM work_person wp WHERE wp.person_id = ?)")
		args = append(args, q.PersonID)
	}
	if q.Category != "" {
		// mixed 影视 library: restrict to works whose files live under the
		// top-level category folder (same rule as /libraries/{id}/categories).
		like := strings.ReplaceAll(strings.ReplaceAll(q.Category, "%", ""), "_", "") + "/%"
		where = append(where, "(w.id IN (SELECT mf.work_id FROM media_file mf WHERE mf.valid = 1 AND mf.relative_path LIKE ?) OR (w.kind = 'series' AND w.id IN (SELECT ew.series_id FROM work ew JOIN media_file mf ON mf.work_id = ew.id AND mf.valid = 1 WHERE ew.series_id IS NOT NULL AND mf.relative_path LIKE ?)))")
		args = append(args, like, like)
	}
	if len(q.TagIDs) > 0 {
		// 多选标签：命中任一标签即匹配（OR，对齐 SakuraMedia media_tag_ids 默认语义）。
		marks := strings.TrimSuffix(strings.Repeat("?,", len(q.TagIDs)), ",")
		where = append(where, "w.id IN (SELECT wt.work_id FROM work_tag wt WHERE wt.tag_id IN ("+marks+"))")
		for _, id := range q.TagIDs {
			args = append(args, id)
		}
	}
	// Filter dimensions (10-dev-plan B2): region / release_family / year and
	// rating ranges / maker / series_name / favorite / watched.
	if v := strings.TrimSpace(q.Region); v != "" {
		where = append(where, "w.region = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(q.ReleaseFamily); v != "" {
		where = append(where, "COALESCE(w.release_family, '') = ?")
		args = append(args, v)
	}
	if q.YearMin > 0 {
		where = append(where, "COALESCE(w.year, 0) >= ?")
		args = append(args, q.YearMin)
	}
	if q.YearMax > 0 {
		where = append(where, "COALESCE(w.year, 0) <= ?")
		args = append(args, q.YearMax)
	}
	if q.RatingMin > 0 {
		where = append(where, "COALESCE(w.critic_rating, 0) >= ?")
		args = append(args, q.RatingMin)
	}
	if q.RatingMax > 0 {
		where = append(where, "COALESCE(w.critic_rating, 0) <= ?")
		args = append(args, q.RatingMax)
	}
	if v := strings.TrimSpace(q.Maker); v != "" {
		where = append(where, "w.maker = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(q.SeriesName); v != "" {
		where = append(where, "w.series_name = ?")
		args = append(args, v)
	}
	if q.Favorite == "1" || q.Favorite == "0" {
		// Bind the flag as an integer: COALESCE(expr, 0) has no column affinity,
		// so a TEXT "1" would never equal an INTEGER column value in SQLite.
		where = append(where, "COALESCE(w.is_favorite, 0) = ?")
		args = append(args, q.Favorite == "1")
	}
	if q.Watched == "1" || q.Watched == "0" {
		where = append(where, "COALESCE(w.is_watched, 0) = ?")
		args = append(args, q.Watched == "1")
	}
	if q.PlayCheck == "1" {
		where = append(where, "EXISTS (SELECT 1 FROM media_file mf WHERE mf.work_id = w.id AND mf.valid = 1 AND mf.play_check = 'bad')")
	}
	if q.UserRatingMin > 0 {
		where = append(where, "COALESCE(w.user_rating, 0) >= ?")
		args = append(args, q.UserRatingMin)
	}
	return strings.Join(where, " AND "), args
}

// OrderBy renders the ORDER BY clause for the requested sort key. Keys with
// NULL / zero semantics (release, climax) place the missing values last in
// both directions; random uses a deterministic sin-hash when a seed is given
// so paging stays stable and a refresh reshuffles by picking a new seed.
//
// Keys: recent (default, updated_at) | added (入库时间) | release (发行时间)
// | title | year | rating | duration (时长) | watched (观看时长)
// | climax (高潮次数) | random.
func (q WorkListQuery) OrderBy() string {
	dir := "DESC"
	if q.Asc {
		dir = "ASC"
	}
	switch q.Sort {
	case "title":
		return "w.title COLLATE NOCASE " + dir + ", w.id " + dir
	case "year":
		return "COALESCE(w.year, 0) " + dir + ", w.id " + dir
	case "rating":
		return "COALESCE(w.critic_rating, 0) " + dir + ", w.id " + dir
	case "added":
		// 入库时间 = 该作品最新一个有效文件的入库时间：重复/新版文件进来后跟着
		// 新版的时间走；新版文件被删掉（只剩旧版）时自动回落到剩下文件里最新的
		// 那个。剧集取各集文件的最大值。没有有效文件时回退 work.created_at。
		return "COALESCE((SELECT MAX(mf.created_at) FROM media_file mf WHERE mf.valid = 1 AND (mf.work_id = w.id OR mf.work_id IN (SELECT ew.id FROM work ew WHERE ew.series_id = w.id))), w.created_at) " + dir + ", w.id " + dir
	case "release":
		if q.Asc {
			return "CASE WHEN COALESCE(w.release_date, '') = '' THEN 1 ELSE 0 END ASC, w.release_date ASC, COALESCE(w.year, 0) ASC, w.id ASC"
		}
		return "CASE WHEN COALESCE(w.release_date, '') = '' THEN 1 ELSE 0 END ASC, w.release_date DESC, COALESCE(w.year, 0) DESC, w.id DESC"
	case "duration":
		return "COALESCE(w.duration_sec, 0) " + dir + ", w.id " + dir
	case "watched":
		return "COALESCE(p.position_sec, 0) " + dir + ", w.id " + dir
	case "played":
		// 最近播放：按播放进度的更新时间，没播过的排在最后。
		if q.Asc {
			return "CASE WHEN COALESCE(p.updated_at, '') = '' THEN 1 ELSE 0 END ASC, p.updated_at ASC, w.id ASC"
		}
		return "CASE WHEN COALESCE(p.updated_at, '') = '' THEN 1 ELSE 0 END ASC, p.updated_at DESC, w.id DESC"
	case "climax":
		if q.Asc {
			return "CASE WHEN COALESCE(w.climax_count, 0) = 0 THEN 1 ELSE 0 END ASC, COALESCE(w.climax_count, 0) ASC, w.id ASC"
		}
		return "CASE WHEN COALESCE(w.climax_count, 0) = 0 THEN 1 ELSE 0 END ASC, COALESCE(w.climax_count, 0) DESC, w.id DESC"
	case "random":
		seed := q.Seed
		if seed < 0 {
			seed = -seed
		}
		seed %= 100000
		if seed > 0 {
			// Deterministic seeded shuffle (sin-hash): the same seed keeps the
			// order stable across pages while a refresh button reshuffles by
			// picking a new seed.
			h := fmt.Sprintf("(sin(w.id * 12.9898 + %d * 78.233) * 43758.5453)", seed)
			return fmt.Sprintf("(%s - floor(%s)), w.id", h, h)
		}
		return "RANDOM()"
	}
	return "w.updated_at " + dir + ", w.id " + dir
}
