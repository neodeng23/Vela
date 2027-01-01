package main

import (
	"net/http"
	"time"

	"github.com/neodeng23/Vela/core/model"
)

// Agent API v1: a stable, machine-readable contract for Hermes agents that
// organize a library. It intentionally delegates writes to the canonical
// endpoints listed in the manifest instead of maintaining a second copy of the
// business logic.
func (s *server) handleAgentManifest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	libs, err := s.q.ListLibrariesWithStats(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	libraryList := make([]libraryJSON, 0, len(libs))
	for _, l := range libs {
		libraryList = append(libraryList, libraryJSONFromStats(l))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"service":        "vela",
		"api_version":    "v1",
		"server_version": version,
		"generated_at":   time.Now().UTC().Format(time.RFC3339),
		"libraries":      libraryList,
		"operations": []map[string]any{
			{"id": "libraries.list", "method": "GET", "path": "/api/libraries", "description": "列出媒体库及统计（id/name/kind/source/root_path|root_cid/video_count/matched_count/unmatched_count）"},
			{"id": "library.scan", "method": "POST", "path": "/api/libraries/{id}/scan", "body": map[string]any{"skip_probe": "可选；true=只列举入库存在性，不探测视频、不刮削"}, "description": "启动扫描任务（202 + job_id）；用 /api/jobs/{id} 轮询"},
			{"id": "library.scrape", "method": "POST", "path": "/api/libraries/{id}/scrape", "body": map[string]any{"kind": "可选", "limit": "0=不限，小批量验证用 1-5", "all": "false 只刮未成功过的作品；true 全量重刮"}, "description": "启动批量刮削任务；全库小时级，未经用户同意不要启动全量"},
			{"id": "jobs.list", "method": "GET", "path": "/api/jobs?limit=50", "description": "任务列表"},
			{"id": "jobs.get", "method": "GET", "path": "/api/jobs/{id}", "description": "任务详情/状态"},
			{"id": "unmatched.list", "method": "GET", "path": "/api/unmatched?library=&limit=", "description": "列出未匹配媒体文件（可能需要人工归类）"},
			{"id": "tags.list", "method": "GET", "path": "/api/tags", "description": "列出标签及作品数"},
			{"id": "scrape.sources.list", "method": "GET", "path": "/api/scrape/sources", "description": "列出刮削源、冷却与最近状态"},
			{"id": "works.list", "method": "GET", "path": "/api/works?library=&q=&kind=&person_id=&tag_ids=&category=&sort=recent|title|year|rating&page=&limit=", "description": "浏览作品；library 支持逗号多库"},
			{"id": "works.get", "method": "GET", "path": "/api/works/{id}", "description": "作品详情（文件、演员、标签、图片、刮削记录、进度）"},
			{"id": "works.patch", "method": "PATCH", "path": "/api/works/{id}", "description": "手改字段；字段会写入 field_owners=user，后续刮削不覆盖"},
			{"id": "works.scrape", "method": "POST", "path": "/api/works/{id}/scrape", "body": map[string]any{"url": "可选：JavDB/JavBus 作品页 URL"}, "description": "单作品刮削"},
			{"id": "works.scrape_preview", "method": "POST", "path": "/api/works/{id}/scrape/preview", "description": "手动刮削预览，返回 token 与字段差异"},
			{"id": "works.scrape_apply", "method": "POST", "path": "/api/works/{id}/scrape/apply", "body": map[string]any{"token": "...", "fields": []string{}}, "description": "应用预览中勾选的字段"},
			{"id": "works.scrape_search", "method": "POST", "path": "/api/works/{id}/scrape/search", "body": map[string]any{"query": "片名/剧名"}, "description": "影视作品（movie/series）手动刮削：按输入名字搜候选与来源，供选择"},
			{"id": "works.scrape_candidate", "method": "POST", "path": "/api/works/{id}/scrape/candidate", "body": map[string]any{"source": "候选来源（如 tmdb）", "id": "候选 ID（如 movie:550 / tv:70523）"}, "description": "影视作品手动刮削：用选中的候选执行刮削"},
			{"id": "works.cover_upload", "method": "POST", "path": "/api/works/{id}/cover", "description": "上传封面图（multipart file，如播放器截帧）；旧 poster 转 still，owner=user"},
			{"id": "works.batch", "method": "POST", "path": "/api/works/batch", "body": map[string]any{"action": "delete|move", "work_ids": []int{}, "target_library_id": 0, "target_cid": "115 可选", "target_path": "本地相对目录可选"}, "description": "整作品批量删除/移动；逐文件返回结果"},
			{"id": "files.rename", "method": "POST", "path": "/api/files/{id}/rename", "body": map[string]any{"name": "新文件名（不能改扩展名）"}, "description": "重命名单个媒体文件并同步 DB"},
			{"id": "files.move", "method": "POST", "path": "/api/files/{id}/move", "body": map[string]any{"target_library_id": 0, "target_cid": "115 目标目录 cid", "target_path": "本地目标相对目录"}, "description": "移动单个媒体文件到目标库/目录并同步 DB"},
			{"id": "files.delete", "method": "DELETE", "path": "/api/files/{id}", "description": "删除媒体文件（115 进回收站 / 本地删除文件）并标记 valid=0"},
			{"id": "files115.list", "method": "GET", "path": "/api/115/files?cid=", "description": "按 115 cid 列出全部条目（目录+文件；id=文件 fid / 目录 cid，含 size/pickcode）；整理下载暂存区用，不依赖 media_file"},
			{"id": "files115.rename", "method": "POST", "path": "/api/115/files/rename", "body": map[string]any{"fid": "文件 fid", "name": "新名（含扩展名，不含 /）"}, "description": "重命名单个 115 文件（按 fid；批量由调用方循环）"},
			{"id": "files115.delete", "method": "POST", "path": "/api/115/files/delete", "body": map[string]any{"fids": []string{}, "parent_cid": "父目录 cid"}, "description": "批量删除 115 文件（进 115 回收站）"},
			{"id": "files115.move", "method": "POST", "path": "/api/115/files/move", "body": map[string]any{"fids": []string{}, "target_cid": "目标目录 cid"}, "description": "批量移动 115 文件到目标目录"},
			{"id": "folders.115_browse", "method": "GET", "path": "/api/115/browse?cid=", "description": "列出 115 目录（传库 root_cid 开始浏览子目录）"},
			{"id": "folders.fs_browse", "method": "GET", "path": "/api/fs/browse?library_id=&path=", "description": "列出本地库子目录（path 相对库根）"},
			{"id": "folders.create", "method": "POST", "path": "/api/folders", "body": map[string]any{"library_id": 0, "parent_cid": "115 可选", "parent_path": "本地可选", "name": "目录名"}, "description": "在指定库/目录下新建文件夹"},
			{"id": "persons.create", "method": "POST", "path": "/api/persons", "description": "新建演员（body {name,category?}；同名/别名已存在时返回 existing"},
			{"id": "duplicates.dismiss", "method": "POST", "path": "/api/duplicates/dismiss", "description": "标记重复组不是重复（保留全部；body {kind:media|works,key}）"},
			{"id": "duplicates.restore", "method": "DELETE", "path": "/api/duplicates/dismiss?kind=media|works&key=", "description": "恢复被忽略的重复组"},
			{"id": "files.stream_stats", "method": "GET", "path": "/api/files/{id}/stream-stats", "description": "播放时 115 实时读取速度（bytes_per_sec）"},
			{"id": "media.invalid.list", "method": "GET", "path": "/api/media/invalid?limit=300", "description": "列出已失效（115/本地已删除）的媒体文件墓碑（valid=0）"},
			{"id": "media.invalid.cleanup", "method": "POST", "path": "/api/media/invalid/cleanup", "description": "清理全部 valid=0 的失效媒体文件记录（不删作品）"},
			{"id": "logs.tail", "method": "GET", "path": "/api/logs?lines=200", "description": "服务端日志最后 N 行（<dataDir>/logs/vela.log）"},
			{"id": "logs.archive", "method": "GET", "path": "/api/logs/archive", "description": "下载服务端日志 gzip 归档"},
			{"id": "settings.list", "method": "GET", "path": "/api/settings", "description": "列出可编辑系统设置（tmdb.api_key / javbus.cookie / gfriends.index_path；secret 只返回是否已设置）"},
			{"id": "settings.put", "method": "PUT", "path": "/api/settings", "body": map[string]any{"key": "tmdb.api_key", "value": ""}, "description": "写入或清空一个系统设置（白名单）"},
			{"id": "cache.stats", "method": "GET", "path": "/api/cache/stats", "description": "派生缓存占用：cache/（播放转码 HLS/remux/字幕/缩略图）与 image-thumbs/ 的字节数、文件数与上限"},
			{"id": "cache.clean", "method": "POST", "path": "/api/cache/clean", "body": map[string]any{"target": "playback"}, "description": "清空一个派生缓存（target = playback | image_thumbs）；正在写的文件跳过，返回 removed/skipped/freed/remaining"},
			{"id": "jobs.cancel", "method": "POST", "path": "/api/jobs/{id}/cancel", "description": "取消本进程正在运行的扫描/刮削任务（运行中的任务立即停止，状态置 canceled）"},
			{"id": "unmatched.attach", "method": "POST", "path": "/api/unmatched/{id}/attach", "body": map[string]any{"work_id": 0}, "description": "未匹配池出口：把未匹配文件挂到已有作品"},
			{"id": "unmatched.create", "method": "POST", "path": "/api/unmatched/{id}/create", "body": map[string]any{"kind": "movie", "title": "", "year": 0}, "description": "未匹配池出口：新建作品并挂上该文件"},
			{"id": "unmatched.ignore", "method": "POST", "path": "/api/unmatched/{id}/ignore", "description": "未匹配池出口：忽略该文件（离开未匹配列表）"},
			{"id": "unmatched.ignore_batch", "method": "POST", "path": "/api/unmatched/ignore", "body": map[string]any{"ids": []int{}}, "description": "未匹配池批量出口：一次忽略多个未匹配文件（仅池内行生效，离开列表，文件不动）"},
			{"id": "duplicates.media.list", "method": "GET", "path": "/api/duplicates/media", "description": "按内容 sha1 分组列出重复媒体文件"},
			{"id": "duplicates.media.resolve", "method": "POST", "path": "/api/duplicates/media/resolve", "body": map[string]any{"keep_file_id": 0, "delete_file_ids": []int{}}, "description": "保留一个重复文件并删除同组其余文件"},
			{"id": "duplicates.works.replace", "method": "POST", "path": "/api/duplicates/works/replace", "body": map[string]any{"keep_file_id": 0, "delete_file_id": 0}, "description": "同一部片子的两文件重复组：删除 delete_file_id，并把 keep_file_id 移到它的位置（同库同目录同名，不重新扫描/刮削）"},
			{"id": "persons.list", "method": "GET", "path": "/api/persons?category=&limit=", "description": "演员列表（domestic/western/western_adult/japanese_adult/other）"},
			{"id": "persons.patch", "method": "PATCH", "path": "/api/persons/{id}", "body": map[string]any{"category": "domestic|western|western_adult|japanese_adult|other"}, "description": "手改演员分类（user 所有权）"},
			{"id": "persons.avatar", "method": "POST", "path": "/api/persons/{id}/avatar", "body": map[string]any{"url": "http(s) 图片地址", "crop": map[string]any{"x": 0, "y": 0, "w": 1, "h": 1}}, "description": "设置自定义头像（也支持 multipart file 上传或 category+file 选 Gfriends）"},
			{"id": "persons.merge_candidates", "method": "GET", "path": "/api/persons/{id}/merge-candidates", "description": "可能的重复演员候选（合并前确认）"},
			{"id": "persons.dismiss_merge_candidate", "method": "POST", "path": "/api/persons/{id}/merge-candidates/dismiss", "description": "标记两位演员不是同一人（body {other_id}），不再出现在合并候选"},
			{"id": "persons.merge", "method": "POST", "path": "/api/persons/merge", "body": map[string]any{"source_id": 0, "target_id": 0}, "description": "合并重复演员（需用户确认）"},
			{"id": "persons.scrape_profile", "method": "POST", "path": "/api/persons/{id}/scrape-profile", "description": "按演员姓名抓资料页（欧美演员走 babepedia：生日/身高/三围/罩杯/出生地/出道年 + 别名；日本成人演员走 javbus：生日/身高/三围/罩杯/出生地）；其他分类返回 skipped"},
		},
		"state_endpoint": "/api/agent/v1/state",
		"rules": []string{
			"删除/移动/改名/合并前先向用户确认目标；删除 115 文件会进入 115 回收站，本地删除不可恢复。",
			"全量刮削/全量扫描是小时级后台任务，未经用户明确同意不要启动；验证用 limit 1-5。",
			"115 访问遵守源冷却与后台预算；不要绕过 Vela server 直接调用 115。",
			"每次写操作后读取响应里的逐文件结果，并调用 /api/agent/v1/state 同步最新计数与任务状态。",
			"目标目录：115 用 folders.115_browse 拿 target_cid；本地用 folders.fs_browse/target_path；不存在的目录可先用 folders.create。",
		},
	})
}

func (s *server) handleAgentState(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	libs, err := s.q.ListLibrariesWithStats(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	libraryList := make([]libraryJSON, 0, len(libs))
	for _, l := range libs {
		libraryList = append(libraryList, libraryJSONFromStats(l))
	}
	var works, videos, unmatched, persons, tags int64
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM work`).Scan(&works)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM media_file WHERE valid = 1 AND file_kind = 'video'`).Scan(&videos)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM media_file WHERE valid = 1 AND file_kind = 'video' AND match_status = 'unmatched'`).Scan(&unmatched)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM person WHERE merged_into IS NULL`).Scan(&persons)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tag`).Scan(&tags)
	dupGroups, dupFiles := 0, int64(0)
	var dupWasted int64
	if rows, derr := s.q.ListDuplicateMediaFiles(ctx); derr == nil {
		groups := duplicateGroups(rows)
		dupGroups = len(groups)
		for _, g := range groups {
			dupFiles += int64(g.Count)
			dupWasted += g.WastedBytes
		}
	}
	jobs, _ := s.q.ListJobs(ctx, 20)
	active := []map[string]any{}
	var activeCount int64
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM job WHERE status IN ('queued','running')`).Scan(&activeCount)
	for _, j := range jobs {
		if j.Status == "queued" || j.Status == "running" {
			active = append(active, map[string]any{
				"id": j.ID, "type": j.Type, "library_id": j.LibraryID.Int64, "status": j.Status,
				"progress": j.Progress, "created_at": j.CreatedAt,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"service": "vela", "api_version": "v1", "server_version": version,
		"generated_at": time.Now().UTC().Format(time.RFC3339),
		"libraries":    libraryList,
		"counts": map[string]any{
			"works": works, "videos": videos, "unmatched": unmatched,
			"persons": persons, "tags": tags,
			"duplicate_groups": dupGroups, "duplicate_files": dupFiles, "duplicate_wasted_bytes": dupWasted,
			"active_jobs": activeCount,
		},
		"active_jobs": active,
	})
}

var _ = model.Now
