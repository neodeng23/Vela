# Vela

Vela 是一套**个人自托管的影音资料库管理与播放系统**：Go 后端负责扫描入库、元数据整理与流媒体输出，React Web 端提供浏览与管理控制台，另带一个 Flutter 编写的 Windows 桌面客户端（基于 libmpv 原生播放）。

- 一个后端，多个入口：浏览器直接访问即可使用；Windows 客户端可直连后端，也可以完全离线独立运行。
- 从"文件"到"可浏览的收藏"：扫描本地目录或网盘目录，自动识别与匹配作品，补全标题、封面、演职人员、标签与评分；识别不了的文件会进入「未匹配」池等待人工处理。

## 功能概览

- **媒体库**
  - 支持本地目录 / 挂载目录与 115 网盘来源，单库独立设置定时扫描、内容产地等。
  - 扫描 / 刮削分开：扫描只做入库与匹配；刮削按需执行（可选"只刮缺失"或全量）。
  - 未匹配池、重复媒体（可保留最新、在两份拷贝间替换位置，或整组全部保留）、无效媒体、空文件夹整理等管理工具。
  - 图片文件（jpg / png / webp / gif 等）随扫描入库，在文件夹视图中与视频混排显示、可放大浏览与管理，不建作品条目。
- **资料与元数据**
  - 可配置的元数据来源与路由、冷却/限流状态一览。
  - 标题、简介、发行日期、片商/系列、评分、演职人员（演员 / 导演均可点进人物页看全部作品）、标签、封面（支持手动改、重刮、上传封面）。
- **浏览与检索**
  - 首页（继续观看、最近添加）、媒体库海报墙、内容页（平铺影片 / 文件夹两种模式，支持排序、随机、标签与片商筛选；文件夹模式下图片与视频混排，图片可放大浏览）、剧集详情（季/集）、演员页、标签页、片商页、全局搜索。
  - 收藏、看过标记、评分、个人进度（续播）。
- **播放**
  - 浏览器：直放（Range）、转封装与按需 HLS 转码；字幕/音轨切换、倍速、全屏、画面截图等。
  - Windows 客户端：libmpv 原生解码（不依赖浏览器编码能力）、内嵌/外挂字幕、音轨、倍速、全屏。
  - VR 网页播放入口 `/vr`：支持 180°/360° 等投影模式的 WebXR 播放（需要 HTTPS，见下文）。
- **管理控制台** `/admin`
  - 仪表盘、媒体库、未匹配、重复媒体、整理、无效媒体、演员、标签、任务中心、刮削源、115 账号、服务端设置、日志。
- **诊断**
  - 播放诊断日志：浏览器播放器与 `/vr` 页面会把播放事件（方案、状态、缓冲、丢帧等）上报到服务端 `<data>/logs/client.log`，便于排查卡顿/黑屏等问题。

## 仓库结构

```
Vela/
├── core/      Go 核心：扫描、识别、刮削、媒体计划/转码、115 存储、数据库模型
├── server/    Go HTTP 服务：REST API + 内嵌 Web 前端静态资源 + /vr 页面
├── updater/   Go 更新器（vela-updater.exe）：更新包校验、程序替换、回滚与恢复
├── web/       React + Vite 浏览端与管理控制台
├── desktop/   Flutter Windows 桌面客户端（media_kit / libmpv）
└── docs/     需求与发布说明文档
```

## 服务端：构建与运行

依赖：Go 1.26+、Node.js 20+（构建 Web 前端时需要）、ffmpeg / ffprobe（播放转码与媒体探测）。

```bash
# 1) 构建前端（产物写入 server/webdist，供 Go 内嵌）
cd web && npm install && npm run build && cd ..
# 或使用 Makefile（会顺带拷贝 hls.min.js）：
make web

# 2) 构建服务端
make build            # 生成 bin/vela-server
make build-win        # 交叉编译 Windows 版 bin/vela-server.exe

# 3) 启动
./bin/vela-server --port 7788 --data /path/to/vela-data
```

主要参数：

| 参数 | 说明 |
| --- | --- |
| `--port` | HTTP 监听端口，默认 `7788`；HTTPS 使用 `port+1`（如 `7789`） |
| `--host` | HTTP/HTTPS 监听地址（默认空 = 所有网卡；传 `127.0.0.1` 仅监听本机回环，桌面独立模式即如此） |
| `--data` | 数据目录；默认位置也可用环境变量 `VELA_DATA_DIR` 指定 |
| `--115-login-app` | 115 扫码登录渠道（同一账号不同实例请使用不同渠道） |

启动后：

- 浏览端：`http://<host>:7788`
- 管理控制台：`http://<host>:7788/admin`
- VR 页面：`https://<host>:7789/vr`（WebXR 需要安全上下文；服务端首次启动会在 `<data>/tls/` 下生成自签证书与 `ca.crt`，在头显/浏览器中信任一次该 CA 即可）
- 健康检查：`GET /api/healthz`

数据目录下主要是：`vela.db`（SQLite 库）、`images/`、`cache/`、`logs/`、`tls/` 等；迁移或备份时整目录拷贝即可。

### 测试

```bash
make test        # Go 单元测试
make test-race   # 带竞态检测
cd web && npm test
cd desktop && flutter test
```

## Windows 客户端

位置：`desktop/`（Flutter Windows + media_kit/libmpv）。发布包是免安装的绿色目录，解压即用。

### 目录内容

```
vela.exe                 客户端主程序
data\                    Flutter 资源（app.so / 图标等）
*.dll                    运行库（含完整版 libmpv-2.dll）
vela-server.exe          内置后端（独立模式需要；与 vela.exe 同目录）
vela-updater.exe         更新器（v0.0.2 起；退出后替换程序文件并重启，独立/连接模式都需要）
package-manifest.json    包清单（v0.0.2 起；记录随包文件的大小与 SHA-256，供自动更新校验与托管）
ffmpeg.exe               （可选，独立模式转码/探测时使用，与 vela.exe 同目录）
ffprobe.exe              （可选，独立模式媒体探测时使用；发布 zip 不含，需自备）
vela-data\               首次运行后生成：客户端配置与本地数据（见下；发布 zip 不含）
```

发布 zip 不包含 `vela-data\`、`ffmpeg.exe`、`ffprobe.exe`、`bin\` 以及用户自建文件；这些由用户自备或在自动更新时原地保留。

### 首次启动：两种模式

第一次打开会让你选择运行方式（之后可在「设置」里重新选择 / 更换服务器）：

1. **连接后端**：填写已有 Vela 服务端地址，例如 `http://192.168.1.100:7788` 或 `https://192.168.1.100:7789`。
   - 使用 HTTPS 自签证书时采用首次信任（TOFU）：第一次连接成功会记住该服务器证书，之后证书变化会拒绝连接；在设置里重新设置连接会清除旧的信任记录。
2. **独立模式**：不依赖外部服务器。客户端会自动拉起同目录下的 `vela-server.exe`（监听 `127.0.0.1:7788`），数据保存在程序目录的 `vela-data\` 里（`vela.db`、`images/`、`cache/`、`logs/` 等）。

### 日常使用

- 顶栏：首页 / 内容 / 搜索 / 管理 / 设置；右侧是最小化、最大化、关闭。
- 左侧媒体库栏：单击库名开关该库是否显示；双击只看这个库；「全部显示 / 全不选」批量切换。
- **内容**（`影片` / `文件夹` 两种模式）：平铺当前库的作品，支持排序、随机、标签筛选；剧集卡片会进入剧集详情页（按季/集浏览）。
- **影片详情页**：封面与信息、演职人员、类型/标签、评分与收藏标记、媒体源列表；单个媒体源直接点「播放」，有多个媒体源时每个源各自带「播放」按钮供选择。支持编辑字段、改封面、刮削、改名 / 移动 / 删除文件、在浏览器中打开 VR 页面。
- **播放器**：空格 播放/暂停，`F` 全屏，`W` 窗口内全屏，`Esc` 退出全屏，`C` 截帧，另有倍速、音轨与字幕选择、续播提示。
- **控制台**：顶栏「管理」包含媒体库（扫描 / 只刮缺失的刮削 / 定时设置）、任务中心、未匹配、重复媒体、演员、标签、刮削源、设置、日志等，与网页端 `/admin` 功能对齐。
- 所有数据（包括窗口位置、媒体库显示开关等）都保存在程序目录的 `vela-data\` 内（`desktop.json` 为模式与服务器地址，`desktop_state.json` 为界面状态，`tls_pins.json` 为 HTTPS 证书信任记录），不写系统盘用户目录。

### 升级方法

从 v0.0.2 起，Windows 客户端可以在「设置 → 更新」里在线更新。**v0.0.1 没有更新器，必须先手动升级一次到 v0.0.2**，之后才能使用自动更新。

#### v0.0.1 → v0.0.2：手动升级一次（新目录 + 迁移数据）

v0.0.1 目录里没有包清单 `package-manifest.json` 和 `vela-updater.exe`，**不要原地覆盖**，请按下面步骤操作：

1. 完全退出客户端。若独立模式提示 7788 端口被占用，先在任务管理器结束残留的 `vela-server.exe`，或重启电脑后再操作。
2. 下载 `Vela-0.0.2-windows-x64.zip`，解压到一个**全新的目录**（例如 `D:\Vela\Vela-0.0.2-windows-x64\`）；不要解压到 v0.0.1 目录上。
3. 把旧目录里的 `vela-data\` 整个移动到新目录（独立模式的 `vela.db`、`images/`、`cache/`、`logs/` 等，以及连接模式的 `desktop.json`、`tls_pins.json` 等客户端配置都在其中）。
4. 旧目录里自备的 `ffmpeg.exe`、`ffprobe.exe`、`bin\` 以及其他用户文件/文件夹，也一并复制到新目录。发布 zip 不含 `vela-data\`、`ffmpeg.exe`、`ffprobe.exe`、`bin\` 与用户文件，不会替你带过去；从 v0.0.2 起自动更新才会原地保护这些文件。
5. 运行新目录的 `vela.exe`，在「设置 → 更新」确认当前版本为 `v0.0.2 (build 2)`，并确认媒体库、播放与设置正常。
6. 旧目录只作为程序回退保留；新版运行后不要再启动旧版（旧目录里仍是升级前的 `vela-data` 旧副本）。确认新版正常后即可删除旧目录。

注意：

- **不要原地覆盖 v0.0.1 目录**：`dartjni.dll` 等旧文件不会被清理，也不会生成 v0.0.2 的包清单，后续自动更新无法正确托管旧文件。解压到新目录后 v0.0.2 自带 `package-manifest.json`，以后首次自动更新才有旧清单可用。
- 浏览器下载/解压的 zip 可能带 Mark-of-the-Web（MOTW），首次启动新 `vela.exe` 可能弹 SmartScreen，点「更多信息」→「仍要运行」即可，属预期现象。
- 下载后可核对 SHA-256：`Get-FileHash .\Vela-0.0.2-windows-x64.zip -Algorithm SHA256`，与 Release 附件 `SHA256SUMS.txt` 或 `latest.json` 的 `sha256` 比对。

#### v0.0.2 起：设置页在线更新

入口：`设置 → 更新`（显示当前版本与「检查更新」按钮；v0.0.2 只在手动点击时访问 GitHub，不会自动检查，也不调用 GitHub API）。

1. 点「检查更新」→ 发现新版本后查看更新说明与打包时间 →「下载更新」。下载可取消，中断后再次下载会尝试续传；完成后校验 zip 大小与 SHA-256。下载完成后若更新包被删除或校验失效，可点「重新下载」再次获取。
2. 校验通过后点「立即更新并重启」并确认。客户端会退出，由随包的 `vela-updater.exe` 替换程序文件并重启到新版本；独立模式会停止本地 `vela-server.exe`，正在进行的播放/扫描会中断。**同步进行中不会允许更新**（会提示「正在同步，完成后再更新」），不会强制中断同步，请等同步结束再试。
3. 更新保留 `vela-data\`、`ffmpeg.exe`、`ffprobe.exe`、`bin\` 以及不在包清单里的用户文件，只替换 `package-manifest.json` 列出的程序文件。连接后端模式只升级本机客户端，远程服务端仍需按部署方式另行更新。
4. 更新成功后，`vela-data\updates\backup\previous\` 会保留约 190–200 MB 的旧程序备份以及 `db\` 下的数据库快照，直到下一次更新开始才清空，**不会自动删除**；确认新版本正常、不再需要回退时可手动删除该备份目录（删除后无法回滚到上一版）。
5. 检查/下载直连 GitHub（`https://github.com/neodeng23/Vela/releases`）。失败时更新区显示错误与日志路径，可点「打开发布页」手动下载 zip。

#### 更新失败、回滚与数据

- 日志与状态：`vela-data\updates\updater.log` 是更新器日志；`result.json` 是上次更新结果（设置页更新区会显示）；`transaction.json` 是事务记录；`pending.json` 是待执行计划；`staging\`、`downloads\` 是解压与下载缓存。新版本启动成功并写出 `ready.json` 后才算更新成功；启动失败（写出 `startup-failed.json` 或在就绪前退出）会自动回滚程序文件并重启旧版。
- **回滚只回滚程序，不回滚数据**：自动回滚与手动 `--rollback` 都只恢复旧程序文件与旧 `package-manifest.json`，保留新版本的 `vela-data\vela.db`、图片与同步结果，**不会**自动恢复 `backup\previous\db\` 的 DB 快照。回滚后请**尽快重新升级到新版**：旧程序通常能打开追加式迁移的新库，但在下一次手动同步拉取 schema 更高的快照前必须升回新版。
- 手动回滚（新版本能启动但不可用，或更新成功后发现严重问题）：关闭客户端，在安装目录运行下面的命令。更新器会结束本安装的 `vela.exe`、`vela-server.exe` 与 ffmpeg/ffprobe 子进程，按 `backup\previous\` 恢复旧程序与旧清单并重启旧版（`--app-dir` 建议显式传入安装目录；也可用 `vela-data\updates\run\vela-updater.exe`，是同一个程序）：

  ```powershell
  .\vela-updater.exe --rollback --app-dir "<安装目录>"
  ```

  仅当 `backup\previous\` 还在时才能回滚。更新成功（`ok`）后不会自动回滚；`timeout`（新版本已启动但未确认）也不会自动回滚，需人工确认是否用 `--rollback`。
- 更新卡住/中断（更新器被杀、断电、长时间停在替换中途，或启动提示「上次更新未完成」）：关闭客户端，在安装目录运行：

  ```powershell
  .\vela-updater.exe --recover --app-dir "<安装目录>"
  ```

  `--recover` 按 `transaction.json` 的阶段处理：`prepared`（备份尚未完成）只把本次已备份的旧条目复制回安装目录，**不删除未备份的旧文件**，然后重启旧版；`backed_up`/`swapped` 按完整备份恢复旧程序并重启旧版；已启动/已提交（`launched`/`ready`/`committed`）时保留新程序与数据，只清理临时文件与旧握手文件，不结束正在运行的新版本——要回退请用 `--rollback`。`--recover` / `--rollback` 都不会自动恢复 DB，也不会自动执行。
- 回滚失败（`result.json` 为 `failed`）：`backup\previous\` 会保留，按更新区显示的日志路径查看 `updater.log`。手动恢复程序：关闭客户端，把 `backup\previous\program\` 里的旧程序文件/目录拷回安装目录覆盖（`vela-data\` 不要动）；随后按需处理 DB。
- 手动恢复 DB（一般不需要）：`backup\previous\db\` 只是手动恢复材料。**新版本已应用同步或写过数据时不要只拷回旧 `vela.db`**（会与 `images/`、`folder-covers/` 不一致）；优先保留新库、升回新程序。只有确认新版本没有应用同步、且旧程序确实无法打开新库时，才先手动备份当前整个 `vela-data\`，再把 `backup\previous\db\` 里的 `vela.db`（以及存在的 `vela.db-wal`、`vela.db-shm`）拷回 `vela-data\`。若 schema 不兼容，可能还要接受图片/同步数据不一致，或重新同步。v0.0.2 不提供 `--restore-db` 自动命令。
- 其他注意：若后端更换了服务器或重装了数据（自签证书变化），到「设置」里重新设置连接以重新信任新证书；如果提示 7788 端口被占用，确认没有残留的 `vela-server.exe` 进程（独立模式固定使用本机 `127.0.0.1:7788`，更新器也会清理本安装目录的残留 server）。

### 自行构建 Windows 客户端

前置：Flutter 3.50.4+、Visual Studio 2022（Desktop development with C++）、Go 1.26+（构建后端与更新器，见 `go.work`）。详见 `desktop/README.md`。

```powershell
# 在仓库根目录：构建内置后端与更新器（发布包需要 bin\vela-server.exe 与 bin\vela-updater.exe）
go build -ldflags "-X main.version=0.0.3" -o bin\vela-server.exe .\server
go build -ldflags "-s -w -H=windowsgui" -o bin\vela-updater.exe .\updater

cd desktop
flutter pub get
flutter build windows --release
# 产物：desktop\build\windows\x64\runner\Release\
# 首次构建或 flutter clean 后会自动下载并校验完整版 libmpv（约 31MB，需要访问 GitHub；见 desktop/windows/LIBMPV.md）
# 本地运行独立模式时，把 bin\vela-server.exe、bin\vela-updater.exe 与可选的 ffmpeg.exe/ffprobe.exe 放进该目录

cd ..
# 打包发布（在仓库根目录；-Version 默认取 desktop/pubspec.yaml，生成 dist\Vela-<版本>-windows-x64\、zip、latest.json、SHA256SUMS.txt，不上传；打印发布命令前会校验本地 tag v<版本> 指向 HEAD，不满足时只给出安全步骤）
powershell -NoProfile -ExecutionPolicy Bypass -File .\desktop\scripts\package_release.ps1
```

## 许可与使用说明

本项目为个人自用的媒体资料管理工具，仅提供媒体库管理与播放能力，不附带任何内容。使用者应自行确保所管理内容的来源与使用方式符合当地法律法规。
