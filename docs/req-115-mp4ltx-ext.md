# 需求：115 改名被钉死扩展名时的兜底（MIDV-569 个案 + 通用规则）

> 状态：**已关闭，方案 A 未实施**（2026-12-30 核对）。个案文件已被改成正常扩展名入库（live DB `media_file` 中 `MIDV-569` 的 `relative_path` 以 `.mp4` 结尾、valid=1、已匹配 work），即走了下文「方案 B」的手动处理路径。扫描扩展名白名单（`core/scan/scan.go` `fileKind`）未加 `.mp4ltx`；若再遇到同类「扩展名+LTX」变体，仍需按方案 A 放行或手动改名。
>
> 原状态：待拍板/待开发。发现于 2026-12-27 整理新片夜场批，需求方 neo 已知情（个案由 Lyra 当面汇报）。

## 个案事实（已实测确认）

`P/new/MIDV-569-LTX.mp4ltx`（fid `3594054673025205477`，7.92GB）：

- 源文件名 `midv-569_restored.mp4LTX`（注意扩展名是 `.mp4LTX`——发布方把 LTX 标记拼在了扩展名里）。
- 115 `files/batch_rename` 对该 fid 的行为（全部实测）：**115 把该 fid 的扩展名钉死为 `mp4ltx`（原扩展名小写），任何不以 `mp4ltx` 结尾的提交名都会被 115 在尾部补回 `mp4ltx`**：
  - 提交 `MIDV-569-LTX.mp4` → 落盘 `MIDV-569-LTX.mp4ltx`
  - 提交 `MIDV-569-LTX-1.mp4` → `MIDV-569-LTX-1.mp4ltx`
  - 提交 `MIDV-569-LTX`（无扩展名）→ `MIDV-569-LTX.mp4ltx`
  - 提交 `MIDV-569-LTX.MP4`（大写）→ `MIDV-569-LTX.mp4ltx`
  - 提交 `MIDV-569-LTX.mp4.ltx`（双扩展名）→ `MIDV-569-LTX.mp4.mp4ltx`
  - 提交 `MIDV-569-LTX.mp4ltx`（与其钉死值一致）→ ok，原样
  - 全部响应 `state:true`；move 出入目录后名字不变（排除列表缓存）。115 的 rename API 对「新扩展名 ≠ 钉死扩展名」的提交一律不生效，且**不报错**。
- 后果：`.mp4ltx` 不在 Vela 扫描的视频扩展名白名单里（`core/scan/scan.go:77`），该文件游离在库外（P/new 目录 116 文件 vs new 库 video_count 115，差的正是这部；`q=MIDV-569` 查无 work）。

## 需求（二选一，neo 拍板；Lyra 倾向 A）

### 方案 A（推荐）：Vela 扫描扩展名白名单放行 `.mp4ltx`

`core/scan/scan.go:77` 的视频扩展名 case 增加 `".mp4ltx"`（以及同模式的 `.mkvltx`、`.wmvltx` 等发布方「扩展名+LTX 标记」变体，若白名单用 case 列表则一并加）。理由：

- 文件本体是正常 mp4（ffprobe 可读，115 自己的 `iv`（is_video）标志也为真——`c115.Entry.IsVideo` 来自 115 元数据）。
- 洗名规则「`_restored`/`_wm`/`LTX` 痕迹 → 番号-LTX」本来就是要把 LTX 标记归一，遇到「标记长在扩展名里」的变体，115 改名 API 有上述钉死行为，文件系统层洗不动——白名单放行是唯一不损数据的路径。
- 改动一行级，无迁移。

### 方案 B：不做

该片留在库外，等 neo 手动处理（115 客户端/网页端改名可能走不同的 API 表面，未验证；或 neo 接受库外）。

## 明确不做

- 不做 115 copy 端点（复制为新名绕过钉死扩展名）——超范围，且会造出 7.9GB 冗余副本。
- 不删源文件重传——7.9GB 无本地副本。

## 验收

方案 A 实施后：对 new 库（id=6）触发一次扫描，`MIDV-569` 出现为 matched work，`video_count` 116，unmatched 不新增。
