# 需求：115 按文件操作的 Agent API 端点（整理下载暂存用）

> 状态：已实现（`9eed1cd`，2026-12-27）。需求方 neo，2026-12-27 提出。本文档是唯一需求来源，开发智能体按此实现，不扩展。

## 背景（为什么需要）

neo 的影片整理流程已从 FUSE 挂载（CD2）和 SakuraMedia 平台迁移到纯 115 云盘 + API 操作：

- **源**：115 网盘 `云下载/` 目录（下载工具的落点，内容为番号视频 + 广告垃圾文件/目录混杂）。
- **目标**：115 `P/new` 目录（Vela "new" 库，library id=6，root_cid `3371210812741911845`）。
- **每轮整理动作**：删广告垃圾 → 按番号规则洗名（剥站名前缀、去 `_restored`/`_wm`/工具名/演员名尾巴）→ 平铺移动进 `P/new`（拆掉文件夹结构）→ 触发 new 库扫描收尾。
- **已弃用**：CD2 FUSE 挂载（不再挂载）、peach、SakuraMedia 平台（后续可能删除）。115 文件操作今后唯一的正式通道是 Vela。

现状缺口：Vela 的 c115 client（`core/c115`）已具备全部底层写能力，但 server HTTP 层只暴露了「库内 media_file id」语义的端点。`云下载/` 里的文件不属于任何库、没有 media_file id，因此整个「整理暂存区」流程在 HTTP 层无法执行。

## 现有底层能力（已核实，直接复用，不要重写）

`core/c115`（生产验证中，9 个库的扫描天天在用，风控节奏内建）：

| 能力 | 方法 | 签名要点 |
|---|---|---|
| 列目录（文件+目录） | `ListAllDir` | `(ctx, cid) ([]Entry, error)`；`Entry` 含 `ID`（文件=fid）、`Name`、`IsDir`、`Size`、`Pickcode` |
| 批量删除 | `Delete` | `(ctx, fids []string, parentCID string) error`，115 进回收站 |
| 批量移动 | `Move` | `(ctx, fids []string, parentCID string) error` |
| 单个改名 | `Rename` | `(ctx, fid, newName string) error`（另有 `RenameByRapid`，普通改名用 `Rename` 即可） |
| 建目录 | `Mkdir` | `(ctx, parentCID, name string) (string, error)` |

## 需求范围（只做这些）

在 server 层新增一组按 115 fid 直接操作的端点，**注册进 `/api/agent/v1/manifest`**（与既有 `folders.115_browse` 同级）。参考实现落点：新文件 `server/api_115_files.go` + `server/server.go` 路由注册 + `server/api_agent.go` manifest 条目。

### 1. 列目录（含文件）

`GET /api/115/files?cid=<cid>`

- 返回该 cid 下**全部条目**（目录 + 文件；现有 `handle115Browse` 是移动弹窗专用的目录选择器，故意过滤文件，**不要改它，另立新端点**）。
- 响应：`{"cid":"...","items":[{"id","name","is_dir","size","pickcode"}]}`。文件 `id` 用 fid，目录 `id` 用 cid。
- 翻页：复用 `ListAllDir`（其内部已处理 115 分页）。

### 2. 改名

`POST /api/115/files/rename`，body `{"fid":"...","name":"新名.mp4"}`

- 单文件一个请求（115 rename API 本身单文件；批量由调用方循环+间隔，服务端不包装批量）。
- 校验：`name` 非空、不允许含 `/`。

### 3. 删除

`POST /api/115/files/delete`，body `{"fids":["..."],"parent_cid":"..."}`

- 批量：直接透传 `Delete`（client 已含批量语义与节流）。

### 4. 移动

`POST /api/115/files/move`，body `{"fids":["..."],"target_cid":"..."}`

- 批量：直接透传 `Move`。

### 通用要求

- 115 未配置时返回 503（与现有 115 端点一致）。
- 错误透传 client 的错误（含风控/限流信息），不要吞。
- 每个端点写 handler 测试（仿照 `server_test.go` 里 115 相关用例的风格，用 fake client）。
- 验收命令：`make test`、`make build`。

## 明确不做（越界即错）

- 不做任务化/异步 job——这些都是秒级同步操作，直接返回结果。
- 不做回收站浏览/恢复端点。
- 不动 `handle115Browse`、不动 `/api/files/{id}/*`（库语义端点）。
- 不做扫描/刮削联动——整理流程的收尾扫描由调用方（Hermes）另行调用现成的 `POST /api/libraries/6/scan`。
- 不做前端 UI。

## 交付后立即要跑的实战验证（neo 侧，Hermes 执行，开发智能体不用做）

对 `云下载/`（cid `3418005214612948111`）现有内容走一遍完整整理：删 6 个广告垃圾文件、按番号规则洗名 ~19 个、23 部正片平铺移入 `P/new`（root_cid `3371210812741911845`）、触发 new 库扫描。此轮即新端点的实战验收。

## 附：目录事实（2026-12-27 实测）

- 115 根目录：`P`、`备份`、`文档`、`影视`、`云下载`。
- `云下载` cid：`3418005214612948111`；`P` cid：`3368579459487631118`。
- `c115LibraryCIDs`（`server/c115cmd.go`）已有 P/new 等库的 cid 映射，可作命名参考但本需求不需要路径解析，端点一律直接吃 cid。
