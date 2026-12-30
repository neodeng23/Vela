# 需求：多集文件（E17E18）的归属展示——episode_range 在 API/UI 透出

> 状态：待开发。发现于 2026-12-29 摩登家庭排查，需求方 neo 已知情（「刮削有异常」排查引出）。

## 现象

影视库剧集 `Modern.Family.S11E17E18.…mkv`（一个文件含两集）：

- 扫描解析正确：`Parsed.EpisodeEnd` 支持（`naming/tv.go`），`scan/match.go` 为 E17、E18 各建了 episode work，`media_file.episode_range = [17,18]` 已落库。
- 但文件实体只挂在 **E17** 的 work 名下；episode work E18 的 `files` 为空。
- server API（`api_works.go` 的 files 输出）**不含 `episode_range` 字段**，前端无法知道这个文件也是 E18 → 详情页 S11E18 显示「无媒体源」，无法播放。

数据没丢：文件在、骨架在、range 在库里，纯粹是 API/UI 没透出。

## 需求（两选一，推荐 A）

### 方案 A：episode 详情聚合「共享同一实体文件的其他集」

episode work 详情的 files 输出中，除本集直挂文件外，附 `shared_files`：同 season 中其他 episode work 的文件里 `episode_range` 包含本集集号的那些。前端在 E18 详情页把该文件列为可播源（播放走同一个 media_file id，无需复制记录）。

- 改动点：`server/api_works.go` episode files 组装处（一个 SQL：按 `episode_range` JSON 包含集号查同 season 的 media_file）+ 前端 files 渲染兼容。

### 方案 B：把 media_file 直挂到 range 内每个 episode work

`scan/match.go` 建多集映射时为每个 episode work 都写一条 media_file 关联（同一实体文件多条 work 引用）。风险：删除/移动单集时同一实体文件出现多引用，删除语义要连带定义（删 E18 会把 E17 在看的文件删掉吗？），不推荐。

## 明确不做

- 不改 `naming` 解析（`E17E18` 已正确解析）。
- 不动 `episode_range` 落库逻辑（已正确）。

## 验收

`GET /api/works/18278`（摩登家庭 S11E18）输出含可播文件（直挂或 shared_files）；详情页该集可点播，播放的是 `Modern.Family.S11E17E18.…mkv`。
