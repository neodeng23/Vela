# 需求：电影作品的 TMDB 合并（同片多文件/上下集被拆成多个 movie work）

> 状态：待开发。发现于 2026-12-29 影视库刮削（BBC「英国特种空勤团：叛逆的勇士」上下两集个案），需求方 neo 已确认「是上下两集」。

## 现象与根因

- 本地两个文件：`纪录片/bbc.英国特种空勤团.叛逆的勇士.mp4` 与 `bbc.英国特种空勤团.叛逆的勇士02.mp4`。
- `naming.cleanTitleText` 只做分隔符清洗，不剥「02」这类集数尾巴 → 扫描按 title 不同建了**两个 movie work**（id 1232「…叛逆的勇士」、1233「…叛逆的勇士02」），各持一个文件。
- TMDB 只有单一条目 `movie:488467`。给 1232 绑定成功后，给 1233 绑同一 id 会撞「TMDB id 全库唯一」约束（persist.go 只对 `series↔series` 冲突做 mergeSeriesWork 折叠，movie 冲突直接报错）。
- 结果：01 已正确刮削；02 永远 not_found 或无法绑定，且与 01 在库里显示为两部独立电影。

## 需求

新增 movie（及 series 以外 kind 通用）的 TMDB 冲突合并，语义对齐 `mergeSeriesWork`：

- 同库两个 movie work 绑定同一 TMDB id 时，把 source 的 media_file 行 `work_id` 改指 target（多文件/多版本自然归并），删除 source 空壳。
- `POST /api/works/{id}/scrape/candidate` 自动走该合并（与 series 行为一致）；同时可暴露手动合并端点（如 `POST /api/works/merge {source_id, target_id}`，校验同 kind 同 tmdb_id）。
- 前端 movie 详情页多文件已是既有能力（媒体源列表），无需改动。

## 验收（本个案）

1233 的文件 `bbc.英国特种空勤团.叛逆的勇士02.mp4` 出现在 1232 名下（files=2），1233 消失，TMDB 仍为 `movie:488467`，01/02 均可播放。

## 明确不做

- 不改 naming（「02」尾巴的清洗属另一议题，牵动面大）。
- 不做跨 TMDB 条目的错误合并兜底（唯一约束报错保留）。
