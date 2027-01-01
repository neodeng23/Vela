# Vela Windows 客户端

Flutter Windows + media_kit（libmpv）原生客户端，双模：

- **连接后端**：填 Mac 后端地址（`http://<mac>:7788` 或 `https://<mac>:7789`）
- **独立模式**：客户端在本机拉起随包的 `vela-server.exe`（`127.0.0.1:7788`），数据存
  工具目录下的 `vela-data\`（与 `vela.exe` 同级的 `vela-data\vela.db`、`images/`、`cache/` 等），`vela-server.log` 也在那里
- **Windows 数据规则**：所有持久数据都在工具目录 `vela-data\` 内（含桌面端 `desktop.json`、Gfriends 索引 `vela-data\gfriends\gfriends-filetree.json`、临时文件 `vela-data\tmp\`），不写 `%APPDATA%` / C 盘

VR 入口保留在设置页「打开 VR 页（浏览器）」与管理区账户页「打开 VR 轻量页」，用系统默认浏览器打开 `<base>/vr/<workId>`；影片详情页不再提供「在浏览器中打开 VR」按钮，壳内不画 WebXR。
管理区（媒体库、扫描、任务、未匹配、刮削源等）在桌面端「管理」tab 与浏览器 `<base>/admin` 均可用。

## 代码结构

```
desktop/
├── pubspec.yaml
├── scripts/
│   ├── package_release.ps1   发布打包：校验构建产物、组装目录、生成包清单/zip/latest.json 并自检（不上传）
│   └── build-android.sh      Android 正式签名 APK 构建（环境封装 → flutter build apk → apksigner 指纹校验 → bin/）
├── android/               Android 工程（签名配置读 key.properties，gitignore）
├── lib/
│   ├── main.dart          Windows 启动：media_kit / window_manager / 模式选择
│   ├── main_android.dart  Android 启动：media_kit / path_provider 数据目录 / 无 window_manager
│   ├── platform_shell.dart 平台层：window_manager 的三处调用（OS 全屏 / 窗口控件 / 拖拽区）按平台分发；Android 走横屏沉浸式
│   ├── shell_platform.dart 当前是哪个壳（isAndroidShell / useAndroidShell）——零依赖，纯 Dart 代码（updater）可读
│   ├── theme.dart         设计 token（对齐 web 端）
│   ├── models.dart        API JSON 模型
│   ├── api.dart           HTTP/JSON 客户端（dart:io，支持自签 HTTPS）
│   ├── app_paths.dart     数据路径：Windows = 可执行文件同级 vela-data；Android = path_provider 应用目录（useAndroidDataDir）
│   ├── config.dart        模式/地址（<工具目录>\vela-data\desktop.json，纯文件 JSON）
│   ├── standalone.dart    启动/停止随包 vela-server.exe（stop 等待自身拉起的 server 退出；ownsServer）
│   ├── sync_controller.dart 独立模式同步：同一时间一个同步，跨页面保留进度，轮询 /api/sync/status，暂停/继续/取消
│   ├── app_shutdown.dart  统一的优雅停机事务（关窗 / 在线更新 / 切模式 / 重启本地服务共用）
│   ├── shell.dart         Windows 壳：无边框顶栏 + 5 个 tab + 窗口状态记忆 + 关窗清理 + 同步互斥/启动握手
│   ├── android_shell.dart Android 壳：两档布局（≥900dp 侧栏 + 顶栏 tab / <900dp 顶部库条 + 底部导航，宽屏顶栏左侧图标按钮可收起/展开媒体库栏），一期无管理 tab（浏览器开 /admin）；系统返回键；AndroidSetupPage 只填服务器地址
│   ├── shell_parts.dart   两个壳共用：媒体库侧栏/顶栏、管理区侧栏、ShellTabBar / ShellBottomNav（tab 按同一份 ShellNavigation.shellTabs 渲染）
│   ├── shell_navigation.dart 每 tab 独立 Navigator 栈 / 壳导航与 tab 可见性 Scope；tab 定义单源（shellTabs / allTabs / tabsWithoutAdmin / shellTabButtonKey）
│   ├── route_observer.dart 每个 Navigator 独立的 RouteObserver（离开详情页自动暂停播放）
│   ├── library_scope.dart 媒体库显示开关（对齐 web 侧栏：单击开关 / 双击只看 / 全部显示 / 全不选）
│   ├── widgets.dart       海报网格、常用组件、showAppDialog、文字选区、longPressAsContextMenu（安卓长按=右键菜单）（WindowControls 从 platform_shell 导出）
│   ├── track_selection.dart 详情卡片与播放器共用的音轨/字幕选择状态
│   ├── player_prefs.dart  播放偏好（vela-data\player_prefs.json，对齐 web prefs.ts）
│   ├── resume.dart        续播判定（>10s 且剩余 >30s 才提示，对齐 web resume.ts）
│   ├── desktop_state.dart 界面持久状态（vela-data\desktop_state.json）；json_file_store.dart 为原子 JSON 读写通道
│   ├── job_progress.dart  后台任务进度文案（对齐 web jobProgress.ts）；task_dock.dart 右下角任务浮窗
│   ├── tag_filter.dart    内容页 / 演员页共用标签筛选条（无码破解固定第一，两行折叠）；ContentMakerBar 片商筛选条
│   ├── file_picker.dart   系统原生文件选择（封面上传 / 头像上传）
│   ├── updater/           在线更新（v0.0.2；Android APK 更新 v0.0.5）
│   │   ├── app_version.dart        版本解析与当前版本读取
│   │   ├── update_manifest.dart    latest.json 校验（按运行平台取资产：windows-x64.zip / android-arm64.apk；字段/URL/size/SHA-256/notes 上限）
│   │   ├── update_service.dart     检查/下载/续传/SHA-256（直连 GitHub，独立 HttpClient）
│   │   ├── update_installer_base.dart 安装器接口 UpdateInstallerBase：Windows helper 替换 | Android FileProvider 系统安装器（权限门 + 重算 SHA + 复制到 cache/updates）
│   │   ├── update_installer.dart   Windows helper：同步互斥检查、复制 helper、写 pending.json、拉起 helper
│   │   ├── update_handshake.dart   ready/startup-failed/result.json 读写与状态解析
│   │   ├── update_controller.dart  更新区状态机（检查/下载/安装/上次结果）
│   │   ├── update_mutex.dart       Local\VelaUpdater-<hex> 互斥量探测与启动提示
│   │   ├── update_files.dart       原子 JSON 读写
│   │   └── update_disk.dart        磁盘可用空间（Windows GetDiskFreeSpaceExW）与空间公式
│   └── pages/
│       ├── setup_page.dart    首次启动：连接后端 / 独立模式
│       ├── home_page.dart     继续观看 + 媒体库 + 最近添加
│       ├── folders_page.dart  统一库/内容浏览（影片/文件夹模式、排序 + 标签/片商筛选、库内搜索、批量管理、收藏/已看三态）
│       ├── folder_image_lightbox.dart 文件夹视图的图片灯箱（方向键切换、右侧移动/重命名/删除）
│       ├── entity_page.dart   演员页（作品列表带库过滤与标签筛选条）
│       ├── maker_page.dart    片商页（该片商全部作品，跟随媒体库过滤）
│       ├── series_page.dart   剧集详情（分季 tab、分集、内嵌播放器 + 自动连播下一集）
│       ├── search_page.dart   搜索标题 / 编号
│       ├── work_page.dart     详情 + 媒体源文件 + 字幕/音轨选择 + 编辑/刮削/手改字段（pages/work/ 下按 part 拆分）
│       ├── player_page.dart   media_kit 播放（plan range/remux/HLS + 续播 + 进度保存 + 音轨/字幕菜单 + 倍速 + 窗口全屏 + 多碟切换）；Android 挂触摸手势层
│       ├── player/
│       │   ├── player_gestures.dart   触摸手势纯函数（对齐 web gestures.ts：双击区/量化 seek/竖滑音量/时钟）
│       │   └── player_touch_layer.dart 触摸手势状态机（单击显隐 / 双击 ±10s / 横滑 seek 松手提交 / 长按 2× / 右半屏竖滑音量仅全屏 / HUD）
│       ├── admin_page.dart    管理控制台子页容器；pages/admin/ 下 13 个 tab（概览/媒体库/未匹配/重复/整理/无效/演员/标签/任务/刮削源/115 账号/设置/日志）
│       ├── admin_nav.dart     管理区导航（4 组 13 项，壳左栏与 AdminPage 共用，对齐 web Admin NAV）
│   ├── settings_page.dart 模式/地址切换、打开管理区/VR 页、嵌入「更新」区与「存储」区
│   ├── settings_storage_section.dart 存储：本机应用数据 / 本地缓存（更新下载 + tmp + imageCache）/ 服务器派生缓存（/api/cache/stats、/clean，三端同 API）
│       ├── settings_playback_page.dart 播放设置（字幕外观、记住/默认音轨与字幕）
│       └── settings_update_section.dart 设置页「更新」区（当前版本/检查/下载/立即更新/上次结果/发布页）
└── windows/               Windows runner（无边框窗口：WM_NCCALCSIZE）+ vela_libmpv.cmake（自动恢复完整版 libmpv）
```

## 构建（Windows，Windows PC）

前置：Flutter 3.50.4+、Visual Studio 2022（Desktop development with C++）+ Windows SDK、Go 1.26+（构建内置后端与更新器）。

```powershell
# 仓库根目录：构建内置后端与更新器
go build -ldflags "-X main.version=<版本>" -o bin\vela-server.exe .\server
go build -ldflags "-s -w -H=windowsgui" -o bin\vela-updater.exe .\updater
go test ./updater/...
go vet ./updater/...
# 备选：make build-win VERSION=<版本> / make build-updater-win / make test / make vet

cd desktop
flutter pub get
flutter analyze          # 基线见「验证记录」；不要求 0 issue
flutter test
flutter build windows --release
```

产物在 `desktop\build\windows\x64\runner\Release\`（`vela.exe`、`flutter_windows.dll`、`data\`、各插件 dll、完整版 `libmpv-2.dll`）。

首次构建或 `flutter clean` 后，`flutter build windows --release` 会在配置阶段自动下载并校验完整版 `libmpv-2.dll`（约 31MB，需要访问 GitHub；逻辑见 `windows/vela_libmpv.cmake` 与 `windows/LIBMPV.md`），下载或校验失败会直接让构建失败，不会退回 media_kit 自带的裁剪版。

`vela-updater.exe` 是 GUI 子系统（`-H=windowsgui`），运行时不弹控制台窗口；`vela-server.exe --version` 输出 `vela-server <version>`（版本由 `-ldflags "-X main.version=..."` 注入，须与 `desktop/pubspec.yaml` 的 semver 一致）。仓库根 `go.work` 包含 `./core`、`./server`、`./updater`；`Makefile` 的 `build-updater-win` 及 `test`/`test-race`/`vet` 覆盖更新器（Windows 进程/互斥量测试需在 Windows 上运行）。

### 准备独立模式文件

本地直接运行 `Release\` 时，把下面的文件复制到 `Release\` 目录（和 `vela.exe` 同目录）：

- `vela-server.exe`：仓库根目录 `go build -ldflags "-X main.version=<版本>" -o bin\vela-server.exe .\server`
- `vela-updater.exe`：仓库根目录 `go build -ldflags "-s -w -H=windowsgui" -o bin\vela-updater.exe .\updater`（v0.0.2 起必须随包；客户端更新时复制到 `vela-data\updates\run\` 再拉起）
- `ffmpeg.exe`：Windows 版 ffmpeg（`vela-server.exe` 通过 PATH / 同目录查找 ffmpeg，客户端启动时会把
  `vela.exe` 所在目录加进子进程 PATH，用于 probe 与转码；没有 ffmpeg 时直放/remux 不受影响）
- `ffprobe.exe`：Windows 版 ffprobe（可选，媒体探测用）

也可以只拷 `vela.exe` 那套文件 + `vela-server.exe` + `vela-updater.exe` 直接跑（连接模式不需要 ffmpeg）。

注意：`ffmpeg.exe`、`ffprobe.exe`、`bin\` 是**用户自备**文件/目录，发布 zip 不包含它们。`Release\` 顶层出现 `bin\`、`ffmpeg.exe`、`ffprobe.exe` 时打包脚本警告并排除（`bin\` 是 updater 保护的 PATH 辅助目录，`Release\` 有它不报错但绝不打包；装配后的 manifest/zip 自检仍会拒绝任何顶层 `bin` 路径）；`Release\` 顶层若出现 `vela-data\`，打包脚本会直接报错（不要用跑过的 Release 目录直接打包，先把运行数据移走）；`Release\` 里的 `package-manifest.json`/`README.md` 不会作为发布内容（由脚本重新生成/从仓库根复制）。

## 更新器与发布

### 组成与产物

```
仓库根
├── updater/                       Go 更新器模块（独立 go.mod；--plan / --recover / --rollback）
├── bin/vela-server.exe            内置后端产物（不入库；--version 输出 `vela-server <版本>`）
├── bin/vela-updater.exe           更新器产物（不入库；-H=windowsgui，随发布包分发）
├── docs/release-notes/v<版本>.md  发布正文 + latest.json 的 notes 来源
└── desktop/
    ├── scripts/package_release.ps1  本地打包脚本（见下）
    └── lib/updater/                 客户端更新逻辑（见「代码结构」）
```

发布包（`dist\Vela-<版本>-windows-x64\`）在 Flutter `Release\` 的基础上：从 `bin\` 取 `vela-server.exe`、`vela-updater.exe`，从仓库根取 `README.md`，并生成 `package-manifest.json`；不含 `vela-data\`、`bin\`、`ffmpeg.exe`、`ffprobe.exe`。

### 互斥量（每个安装目录一把）

- 名字：`Local\VelaUpdater-<hex>`。`<hex>` = 规范化 `app_dir`（绝对路径、`clean`、小写、无尾随分隔符，不解析符号链接）的 SHA-256 前 16 字节（32 位小写 hex）。Dart（`update_mutex.dart`）与 Go helper 必须一致地计算。
- helper 用 `CreateMutexW` 创建并在整个生命周期持有，直到新版本就绪/回滚/超时收尾完成；进程崩溃由 OS 释放。`ERROR_ALREADY_EXISTS` 的第二个 helper 直接退出：**先取互斥量再读 pending**，互斥量被持有时连 pending 都不读，不写 `result.json`、不删 pending、不碰任何文件，避免覆盖/破坏正在运行的 helper 的结果与计划。取得互斥量后才读 pending，读取失败时在持锁状态下写 `not_applied`、删 pending 并释放锁。
- 客户端侧：`UpdateInstaller.install()` 启动 helper 前检查 `pending.json` 与互斥量；手动启动 `vela.exe` 时若互斥量被持有，用原生 MessageBox 提示「正在更新，请稍候」后退出（此时不创建主界面）。helper 拉起的进程带 `VELA_UPDATE_LAUNCH`，豁免该检查。

### 启动握手与 `result.json`

- `VELA_UPDATE_LAUNCH` 只由 helper 设置：
  - `new:<token>`：new 版本。`_start()` 完整成功（独立模式 server 已就绪、`ping` 通过、`scope.load()` 完成）后原子写 `vela-data\updates\ready.json`（`schema_version=1`、`token`、`version`、`build`、`pid`、`at`）；失败写 `startup-failed.json`（`schema_version=1`、`token`、`message`、`at`）。独立模式若 `StandaloneServer.ownsServer == false`（复用了别的 server）视为启动失败。
  - `rollback`：回滚拉起的旧版本，跳过互斥量检查，但不写 `ready`/`startup-failed`，避免旧版被误认为新版本已就绪。
  - 无该变量：用户手动启动，不写握手文件。
- helper 启动时先删除旧的 `result.json`/`ready.json`/`startup-failed.json`；只接受 token 匹配的握手（`ready` 还要求 version/build/pid 匹配本次启动），等待最长 **360 秒**。`ready` 到达即提交；`startup-failed`、ready 之前进程退出（无论退出码）都回滚程序；到期限仍无握手且未退出则**不回滚**。
- `result.json` 在 `vela-data\updates\result.json`，字段：`schema_version`、`status`、`from_version`、`to_version`、`message`、`log_path`、`started_at`、`finished_at`、`acknowledged`。客户端启动后对 `acknowledged == false` 的终态只弹一次提示并原子改写为 `true`；设置页更新区始终显示最近一次结果。

| status | 含义 | 客户端表现 |
| --- | --- | --- |
| `starting` | helper 已写、新版本已启动，尚未确认 | 不弹终态；启动时短轮询等终态 |
| `ok` | 收到 `ready`，已提交 | 「已更新到 vX」 |
| `rolled_back` | 新版本启动失败，已回滚程序文件并重启旧版；DB 保留新库 | 「新版本启动失败，已回滚到 vX」 |
| `not_applied` | 未应用到程序文件就退出（父进程 60s 未退出/无法确认、其他实例、7788 被占、zip/清单校验失败、解压/磁盘/备份前失败等）；替换前失败在父进程已退出后会自动重启旧版，父进程/实例/清理/端口类失败不重启 | 「上次更新未执行/未应用，当前版本未变」 |
| `timeout` | 新版本已启动，但期限内未收到 `ready`/`startup-failed` 且未退出；未回滚 | 「新版本已启动但未确认」；需人工确认或 `--rollback` |
| `failed` | 回滚失败或状态未知 | 「更新失败」+ 日志/备份路径，按 README 手动处理 |

### 包清单、托管集合与备份

- zip 只允许单一顶层目录 `Vela-<version>-windows-x64/`；`package-manifest.json` 在该顶层目录根部（就是安装根），**不是**与顶层目录并列。zip 条目统一用 `/`。
- `package-manifest.json`（UTF-8 无 BOM）：`schema_version=1`、`version`（`X.Y.Z`）、`build`（pubspec 的 `+N` 数字）、`files[{path,size,sha256}]`、`installed_size`（所有文件 size 之和）。`files` 不含 manifest 自身；`path` 相对安装根、`/` 分隔、按 path 排序；`sha256` 为 64 位小写 hex。
- helper 校验：必需文件 `vela.exe`、`vela-server.exe`、`vela-updater.exe`、`data\app.so`、`libmpv-2.dll`、`package-manifest.json`；拒绝 `vela-data\`、`ffmpeg.exe`、`ffprobe.exe`、`bin\`；清单与 payload 的文件集合完全一致（不多不少，大小写不敏感重名拒绝）；逐文件 size/SHA-256 与 `installed_size` 校验。`libmpv-2.dll` 在 helper 侧只做「大小 > 裁剪版 29,764,622 字节」的 sanity check，不写死完整版 size/SHA-256（避免以后换 libmpv 后旧 helper 拒收新包）；**完整版精确 size/SHA-256 由发布脚本在打包前校验**。
- 托管集合：`new` = 新清单的顶层条目 ∪ `{package-manifest.json}`；`old` = 安装根旧 `package-manifest.json` 的顶层条目（旧清单不存在才退化为 `old = new`；存在但非法则失败）；`managed = old ∪ new`。只管理顶层条目：`data\` 整体移动，其他顶层文件逐个移动；同名的用户文件若恰在新清单顶层名中会先备份再覆盖。`vela-data\`、`ffmpeg.exe`、`ffprobe.exe`、`bin\`、用户自建且不在新旧清单里的文件、其他目录都不移动/不删除。
- 更新顺序：先取互斥量、读 pending 并等父进程退出/清理本目录进程/做端口检查 → 校验其余 plan 字段与 zip → 清 staging、解压并校验清单 → 清空 backup 并写 `active-token` → 把 `managed` 的旧顶层条目移到 `vela-data\updates\backup\previous\program\`，同时把 `vela.db`/`-wal`/`-shm`（存在才复制）复制到 `backup\previous\db\` → 同卷 rename 交换新条目 → 启动新版本并握手。成功/回滚/超时后 `backup\previous\` 都保留到下一次更新开始（约 190–200 MB 旧程序 + DB 快照）；`--recover`/`--rollback` **不恢复 DB**。
- 替换前失败的自动重启规则：父进程超时/无法确认退出、同目录其他实例、枚举/清理进程失败、7788 被占用时不重启旧版（旧实例可能仍在或启动必然失败）；父进程已退出且无其他实例时，zip/清单/解压/磁盘/备份/交换/写事务失败若恢复成功，写 `not_applied` 并用 `VELA_UPDATE_LAUNCH=rollback` 重启旧版；恢复失败写 `failed`、保留备份、不启动。
- zip 失败分类：结构/条目/内容非法（含解压长度超过声明值）删除 zip；磁盘/权限等环境 I/O 错误保留 zip；包清单校验不通过删除 zip；旧 `package-manifest.json` 非法保留 zip。`prepared` 备份中途失败且自动恢复失败时事务保留 `prepared`，供 `--recover` 重试。
- `updates\` 下的文件：`run\vela-updater.exe`、`downloads\`、`staging\<to_version>\`、`backup\previous\program\`、`backup\previous\db\`、`backup\previous\active-token`（本次备份事务的 `launch_token` 标记，`prepared` 恢复只认匹配标记）、`transaction.json`、`pending.json`、`result.json`、`ready.json`、`startup-failed.json`、`updater.log`（超过 2 MiB 轮转为 `updater.log.1`）。

### `--recover` 与 `--rollback`

两者都由 `vela-updater.exe` 执行、受同一把互斥量保护，都需要用户明确运行；不会自动执行（不写 RunOnce/注册表），也都不自动恢复 DB。建议显式传 `--app-dir "<安装目录>"`：

```powershell
.\vela-updater.exe --recover  --app-dir "<安装目录>"
.\vela-updater.exe --rollback --app-dir "<安装目录>"
```

- `--recover`（helper 崩溃/被杀/断电后恢复）：读取 `transaction.json` 的 phase。`prepared`：结束同目录残留进程后，仅当 `active-token` 匹配本次事务时把 backup 中**已有**条目复制回安装目录，**不删除 appDir 中任何条目**（未备份的旧文件保留）；恢复 0 条时不复制；写 `not_applied`、事务置 `rolled_back`、重启旧版。复制失败时写 `failed` 但事务**保留 `prepared`**、不重启，可修复阻塞后重试。`backed_up`/`swapped`：按 backup **完整恢复**旧程序文件与清单（删除新条目、恢复旧清单）、重启旧版、写 `not_applied`。`launched`/`ready`/`committed`：**向前恢复**，保留新程序与新 DB，只清理 staging/downloads/pending 和旧握手文件（必要时写 `failed`/保留结果），不结束正在运行的新版本。要回退必须显式 `--rollback`。
- `--rollback`（显式回退）：事务为 `prepared` 时与 `--recover prepared` 一样做非破坏性部分恢复（只复制标记匹配的已备份条目、不删除未备份旧文件；有恢复写 `rolled_back`，无恢复写 `not_applied`；失败保留 `prepared` 供重试）。其他阶段按 `backup\previous` 完整恢复旧程序与旧清单（旧清单原本不存在则删除新清单；备份为空则失败），结束新 `vela.exe`/server/ffmpeg，先写 `rolled_back` 再重启旧版；**不恢复 DB**。适用于 `launched`/`ready`/`committed` 之后或用户确认新版本不可用；`backup\previous` 已被下一次更新清空时无法回滚。旧程序若不能读新库，按根 README 手动处理 DB（仅作手动恢复材料，不自动还原）。事务日志存在但损坏时 `--recover`/`--rollback` 均拒绝，不猜阶段。

### 发布打包 `desktop/scripts/package_release.ps1`

在仓库根目录（或任意 cwd，脚本按 `$PSScriptRoot\..\..` 解析仓库根）执行：

```powershell
# 默认：-Version 取 desktop/pubspec.yaml 的 semver，-NotesFile 取 docs\release-notes\v<Version>.md，-OutDir 为 <仓库根>\dist
powershell -NoProfile -ExecutionPolicy Bypass -File .\desktop\scripts\package_release.ps1

# 显式参数（-NotesFile / -OutDir 的相对路径按仓库根解析）
powershell -NoProfile -ExecutionPolicy Bypass -File .\desktop\scripts\package_release.ps1 `
  -Version <版本> -NotesFile docs\release-notes\v<版本>.md -OutDir dist
```

前置：已构建 `bin\vela-server.exe`、`bin\vela-updater.exe` 与 `desktop\build\windows\x64\runner\Release\`；已写好 `docs\release-notes\v<Version>.md` 与根 `README.md`。脚本**不运行测试、不访问网络、不上传/发布；只读检查本地 git tag 与 HEAD（不联网、不执行 `git push`/`gh`）**；`-OutDir` 不能位于 `Release\` 目录内。

校验（任一项失败：`ERROR: ...` 写到 stderr，`exit 1`；校验阶段失败不动 `dist\`）：

1. `desktop/pubspec.yaml` 的 `version` 必须是 `X.Y.Z+N`；`-Version`（默认取 `X.Y.Z`）必须等于 pubspec 的 semver。
2. `Release\vela.exe` 的版本资源：`ProductVersion` 必须等于 `X.Y.Z+N`；`FileVersion` 接受 `X.Y.Z+N` 或数字形式 `X.Y.Z.N`。
3. `bin\vela-server.exe --version` 退出码 0 且输出精确等于 `vela-server X.Y.Z`；`bin\vela-updater.exe` 存在。
4. 完整版 libmpv：脚本从 `desktop\windows\vela_libmpv.cmake` **动态读取** `VELA_LIBMPV_DLL_SHA256` 与 `VELA_LIBMPV_DLL_SIZE`（各必须恰好一条；缺失/重复/非数字/非正数都报错，脚本不另存常量、无 fallback），校验 `Release\libmpv-2.dll` 的实际字节数与 SHA-256；构建侧换 libmpv 时只改 cmake 即可。
5. `Release\` 必需文件：`vela.exe`、`data\app.so`、`data\icudtl.dat`、`libmpv-2.dll`、`flutter_windows.dll`、至少一个 `*_plugin.dll`；`Release\` 顶层出现 `vela-data\` 直接报错；顶层 `bin\`、`ffmpeg.exe`、`ffprobe.exe` 不复制并给出警告（`bin\` 是 updater 保护的用户 PATH 辅助目录，绝不能进包）。
6. 发布说明：默认 `docs\release-notes\v<Version>.md`，必须存在、非空、合法 UTF-8，且 UTF-8 字节数 ≤ 32 KiB（与客户端上限一致）。

输出（全部用 `[IO.File]::WriteAllText(..., [Text.UTF8Encoding]::new($false))` 写成 UTF-8 无 BOM）：

- `dist\Vela-<ver>-windows-x64\`：先安全删除 `dist\` 下本版本同名旧目录（只删 `dist\Vela-<ver>-windows-x64` 与同名旧 zip；不碰 `dist\` 其他文件），再从 `Release\` 递归复制除 `vela-data\`、`bin\`、`ffmpeg.exe`、`ffprobe.exe`、`package-manifest.json`、`README.md` 外的全部文件，然后从 `bin\` 复制 `vela-server.exe`、`vela-updater.exe`，从仓库根复制 `README.md`，最后生成 `package-manifest.json`。组装目录中任何位置的 `vela-data` 路径、`ffmpeg.exe`/`ffprobe.exe` 都会被拒绝；顶层 `bin` 目录或任何顶层 `bin/...` 路径在装配后、manifest 自检和 zip 自检中都被拒绝（`data\bin\...` 不是顶层 `bin`，与 updater 语义一致，允许）。
- `dist\Vela-<ver>-windows-x64.zip`：唯一顶层目录 `Vela-<ver>-windows-x64/`；条目名一律 `/`，由脚本用 `[System.IO.Compression.ZipFile]::Open(Create)` + `CreateEntryFromFile` 逐项写入（Windows PowerShell 5.1 / .NET Framework 的 `ZipFile.CreateFromDirectory` 会写出反斜杠条目名，故不使用它），不带单独的目录条目；`package-manifest.json` 排在包根。
- `dist\latest.json`：`schema_version=1`、`version`、`build`、`tag`（`v<ver>`）、`built_at`（打包时 UTC，`yyyy-MM-ddTHH:mm:ssZ`）、`release_url`、`notes`（发布说明原文）、`assets.windows-x64.{name,url,size,sha256,installed_size}`；`url` 为版本钉死地址 `https://github.com/neodeng23/Vela/releases/download/v<ver>/Vela-<ver>-windows-x64.zip`；`size`/`sha256` 对最终 zip 现算，`installed_size` 来自清单。
- `dist\SHA256SUMS.txt`：两行 `sha256sum` 兼容格式（zip 与 `latest.json`），供人工核对。

自检（写完后重新从磁盘读取，不通过则 `exit 1` 并清理本次产生的输出）：重新解析 `latest.json` 核对 `schema_version`/`version`/`build`/`tag`/`built_at` 格式/`release_url`/`notes` 原文/资产 `name`/版本钉死 URL/`size`/`sha256`/`installed_size` 与实际 zip、清单一致；检查 `latest.json` 与 `package-manifest.json` 无 BOM；重新打开 zip 核对唯一顶层目录、`package-manifest.json` 位于包根且与磁盘清单逐字节一致、zip 内文件集合与清单完全一致（除 manifest 外不多不少）、逐文件 size/SHA-256 一致、无 `vela-data`/`ffmpeg.exe`/`ffprobe.exe`/顶层 `bin` 条目。失败时（包括组装/自检阶段）会删除本次运行涉及的 `dist\Vela-<ver>-windows-x64\`、同名 zip、`latest.json`、`SHA256SUMS.txt`，避免留下半成品；`dist\` 下其他文件不受影响。

脚本只打印后续人工发布命令与 Web UI 提示，不执行 `git push`/`gh`。打印前做只读本地 tag 检查（不联网；工作区脏只给 WARN，信息性）：

- 本地 `refs/tags/v<版本>` 存在且 `v<版本>^{commit} == HEAD`：才打印下面的可直接执行命令（带 `--verify-tag`）；并提示 origin 未被联系、`--verify-tag` 只保证远端 tag 存在，不保证指向 HEAD。
- tag 缺失/指向其他提交/git 不可用：只打印 WARN 与安全步骤（确认 HEAD → 建 tag → `git rev-parse "v<版本>^{commit}"` 校验 → `git push origin v<版本>` → 再对已存在 tag 用 `--verify-tag` 建 draft）；**不打印可直接执行的 `gh release create`**。明确禁止让 gh/GitHub 从默认分支自动建 tag；已推送的错误 tag 不得强移，应重建发布或升版本。

```powershell
# 1) tag 必须指向发布 commit（脚本不创建/不推送 tag；需先完成上面的本地 tag 校验）
git push origin v<版本>
# 2) 有 gh 时：先建 draft，上传 zip 与 latest.json 两个资产，核对/冒烟后再发布
gh release create v<版本> --verify-tag --draft --title "Vela <版本> (Windows x64)" --notes-file docs\release-notes\v<版本>.md
gh release upload v<版本> dist\Vela-<版本>-windows-x64.zip dist\latest.json
gh release edit v<版本> --draft=false
```

没有 `gh`（当前打包机未安装）时用 GitHub Web UI：打开 `https://github.com/neodeng23/Vela/releases/new`，**选择已推送的既有 tag `v<版本>`**（不要让 GitHub 自动新建 tag）建 **draft**，标题与正文取发布说明，把 zip 与 `latest.json` 上传到同一个 Release，核对资产名/size/digest 并冒烟后再发布。`latest` 指针只在发布时移动；`zip` 与 `latest.json` 必须都上传完再发布；已发布资产不覆盖，每次发布升版本。发布前人工执行 `git ls-remote --tags origin refs/tags/v<版本>` 并与本地 `git rev-parse "v<版本>^{commit}"` 对照（脚本不联网核对 origin）。

## 验证状态与已知限制

- 窗口关闭时若独立模式的 server 是本客户端拉起的，会随客户端一起结束（`onWindowClose`）。
- **2026-12-25 Windows PC 首次 Windows 编译通过**：`flutter build windows --release` 67.4s exit 0（Flutter 3.47.2 + VS BuildTools 2022 17.14 + Win10 SDK 10.0.26100）；产物及 `vela-server.exe`/`ffmpeg.exe`/`ffprobe.exe` 已放到 `D:\Vela\output`（vela.exe sha256 `16fcd700…9acecf`；vela-server.exe 由 Mac 交叉编译，含 Windows 文件锁实现 `core/scrape/slot_lock_windows.go`）。
- **2026-12-25 晚重编（`69cbb88`）**：去掉 shared_preferences，配置落 `<exe dir>\vela-data\desktop.json`；runner `main.cpp` 把 TMP/TEMP/TMPDIR 指到 `<exe dir>\vela-data\tmp`；独立模式 `--data`/日志也在 `vela-data`。Windows PC：`flutter pub get` / analyze 0 issue / test 5/5 / `flutter build windows --release` 34.0s exit 0；`vela.exe` sha256 `406804C4…52E2F` 已复制到 `D:\Vela\output`。`vela-server.exe`（69cbb88）不传 `--data` 实测在 `D:\Vela\output\vela-data` 建 vela.db/tmp，`C:\Users\...\AppData\Roaming\Vela` 不存在。文档监听已删除（手动扫描 + 定时扫描），Gfriends 索引预置在 `D:\Vela\output\vela-data\gfriends\gfriends-filetree.json`，缺失时自动从 GitHub 下载。GUI 仍未实跑。
- **2026-12-28 升级 Flutter 3.50.4（修复播放器点击进度条跳播闪退）**：根因是 Flutter 3.47.2 在 pushed route 中的 Slider 序列化出孤儿语义节点，引擎 `ui::AXTree::Unserialize` 拒绝更新后无障碍树冻结，后续 reparenting 更新在 `AccessibilityBridge::CreateRemoveReparentedNodesUpdate` 空指针崩溃（上游 flutter/flutter#190357；修复 PR #193372，CP-stable #198077，已进入 3.50.3+）。改为 Flutter 3.50.4（Dart 3.14.4）构建，`pubspec.yaml` 约束与构建前置同步提升到 3.50.4+；`pubspec.lock` 随 SDK 更新 `test_api 0.7.14` 并新增传递依赖 `listen 1.0.1`，`windows/flutter/generated_plugin*` 由工具重新生成。验证：`flutter analyze` 仅 20 条 `material.dart` 弃用 info（无 error/warning）、`flutter test` 12/12 通过、`flutter build windows --release` 108.5s 成功；UIA 对照：3.47.2 打开播放器后语义树冻结（无 Slider/控制按钮），3.50.4 立即出现进度/音量 Slider 与控制按钮，真实鼠标点击进度条中点跳到 54:24（服务端 progress 更新为 3264s、stream-stats 持续拉流），又分别点击 10%/80%/45%（10:54 / 1:27:00 / 48:33）均正常，进程无崩溃、无新 dump；收起/重开播放器语义树正常刷新。残留风险：更进一步的嵌套 reparenting 修复（flutter/flutter#195448）目前只在 master，3.50.4 未包含；窗口全屏/全屏（OverlayPortal 重挂载）路径本次未完成有效验证。本次仅改代码与记录，未更新发布目录产物。
- **2026-12-28 窗口全屏保留顶栏**：播放器「窗口全屏」（W/按钮）的 OverlayPortal 由 `Positioned.fill` 改为从 `velaTopBarHeight`（48）起铺到窗口底部，顶栏（VELA/导航/最小化/最大化/关闭）保持可见可点，播放器仍盖住侧栏与详情页；「全屏」（F）仍为整窗 + OS 全屏。验证：`flutter analyze` 仅原有 20 条 `material.dart` 弃用 info、`flutter test` 12/12 通过、`flutter build windows --release` 91.6s 成功；临时 widget 测试（真实 PlayerPanel + 根 OverlayPortal，按 W 进入窗口全屏）断言退出胶囊位于顶栏下方且顶栏仍可点击，通过后已删除；真实 exe 的鼠标点按未验证（CUA 授权超时）。本次仅改代码与记录，未更新发布目录产物。
- **2026-12-28 音轨/字幕选择修复 + 详情卡片入口 + 去掉详情页 VR 按钮**：根因：① 旧 `_selectAudio` 用 `t.id == '${ordinal+1}' || t.id == '$ordinal'` 猜 mpv 原生音轨 id，选 ordinal=1 时先命中 id `1`（pcm）仍选第 1 条；真实流探测（文件 3263，`/api/files/3263/tracks`：ordinal0=`a_pcm/int/lit`、ordinal1=`ac3`；mpv 原生 audio id 1=pcm_s16le、2=ac3）确认服务端 ordinal 应按「原生轨道过滤 auto/no 后的顺序」映射 `native[ordinal]`，实测 `setAudioTrack(native[1])` 后 mpv `audio-codec-name` 由 pcm_s16le 变为 ac3。② 旧 `_mpvSubtitleSid` 按 codec+lang/title 匹配，头文字D 两条 chi PGS 元数据相同永远命中 id 1；改为同样按 ordinal 取原生字幕。③ 窗口全屏层挂在根 Overlay，旧 `PopupMenuButton`（`useRootNavigator` 默认 false）的菜单路由压在嵌套 Navigator 上被全屏层盖住 → 全屏点音轨/字幕没菜单；改为 `useRootNavigator: true`（详情卡片 `showMenu` 也走 `useRootNavigator: true`）。④ 控制条 2.6s 自动隐藏会卸载 `PopupMenuButton`，`showButtonMenu()` 的 `.then` 里 `if (!mounted) return` 丢弃选中 → 菜单打开期间冻结自动隐藏（`_menuOpen`），菜单关闭后重新计时。⑤ 旧保存关闭字幕发 `subtitleOrdinal: -1`，服务端 `handlePutPlayTracks` 只收 0–63/null 返回 400 被吞掉；现在关闭传 null。改动：新增 `desktop/lib/track_selection.dart`：`TrackSelection`（详情与播放器共享；加载 `/tracks`、按进度/默认字幕语言恢复、选择即通知并保存）与共用菜单 builder（子项按 `1.` 编号、图形字幕标注、`●` 选中标记）；`api.dart` 的 `saveTrackPrefs.subtitleOrdinal` 改可空；`player_page.dart` 删除旧轨道状态/匹配/保存逻辑，`_applyTracksToPlayer` 在打开完成与 native tracks 事件时把选择套到 mpv（字幕关闭→`SubtitleTrack.no()`、内嵌→`native[ordinal]`、外挂→`SubtitleTrack.uri`）；`work_page.dart` 删除「在浏览器中打开 VR」按钮、`_openVr` 与 `url_launcher` import，「编辑字段」右边新增「字幕」「音轨」按钮（`_DetailTrackMenu`，与播放器共用菜单项与 `TrackSelection`；无字幕/单音轨时禁用；播放/切换文件/收起播放器同步目标文件）。README 同步去掉详情页 VR 入口描述。验证：`flutter analyze` 21 条 `material.dart` 弃用 info（原 20 条 + 新增 `track_selection.dart` 同一条，无 error/warning）；`flutter test` 12/12 通过。临时 widget 测试（真实 media_kit Player + `VideoController` + 根 OverlayPortal + 合成多轨 MKV；通过后已删除）：窗口全屏下打开音轨菜单，停留 3s（>2.6s）菜单仍在且按钮未卸载，点 `2. chi · ac3` 后 `audioOrdinal=1`、保存 `{audio:1, subtitle:0}`；字幕菜单显示 `● 1. chi（图形字幕）`、`2. chi（图形字幕）`、`3. hdmv_pgs_subtitle（图形字幕）`，点第 2 条后 `emb-1`、保存 `subtitle=1`；点「关闭」保存 `subtitle=null`；再次打开音轨显示 `● 2. chi · ac3`；Esc 关菜单/退窗口全屏正常。临时 widget 测试（`WorkDetailPage` + `_FakeApi` 按真实 3178 数据形状；通过后已删除）：「继续播放 → 编辑字段 → 字幕 → 音轨」同一行且依次靠右，`在浏览器中打开 VR` 不存在；字幕菜单默认选中第 1 条中文 PGS，选第 2 条保存 `audio:0,subtitle:1`，再选 ac3 保存 `audio:1,subtitle:1`，重开菜单选中标记跟随，关闭字幕保存 `subtitle:null`。真实流探测（头文字D 文件 3263）：外挂 SRT 可 `sub-add` 并选到 `sid=4`；**既有局限（非本次引入）**：随包 libmpv（2023-09-24）不带位图字幕解码器，mpv 日志 `Could not open libavcodec subtitle decoder` / `Could not find subtitle decoder for format 'hdmv_pgs_subtitle'`，真实流选 3 条内嵌 PGS 时 mpv `sid` 仍为 `no`、无法渲染，文本/外挂字幕不受影响；本次未改 libmpv/转码路径。发布目录 `F:\Vela\Vela-0.0.1-windows-x64` 已覆盖：`vela.exe`（sha256 `03CAFAE3…C973E`）、13 个运行时 DLL、`data\`（`app.so` 7,848,920 bytes sha256 `5F55CBD3…C105C` + flutter_assets + icudtl.dat，共 10 文件），与构建产物 SHA-256 全一致；未复制 build 下 `vela-data`；发布目录 `vela-data` 覆盖前后 28,986 个文件（路径/大小/mtime/SHA-256）清单完全一致，`desktop.json`/`desktop_state.json`/`player_prefs.json` 哈希未变，`play_progress` 3178 行仍为 `5260/6532/0/0`；保留 `vela-server.exe`、`README.md`、`dartjni.dll`、`native_assets.json`，未更新 zip、未重编 server。真实 exe 的鼠标操作待完全退出旧进程并重启 `vela.exe` 后验证（当前运行进程仍为旧镜像）。
- **2026-12-28 恢复完整版 libmpv，内嵌 PGS 图形字幕可解码**：按 `desktop/windows/LIBMPV.md` 把随包裁剪版（30MB，2023-09-24，缺 libavcodec 位图字幕解码器与 TrueHD 解码器）换回文档指定的官方 shinchiro 完整版 `libmpv-2.dll`（121,627,648 字节，sha256 `CD99C0F0…33CD46`，mpv `v0.42.0-5-g55d3feb45`；与文档记录哈希一致），已放回三处：`build/windows/x64/libmpv/`、`build/windows/x64/runner/Release/`、发布目录 `F:\Vela\Vela-0.0.1-windows-x64\`。验证：`flutter build windows --release` 成功（12.0s）且 Release 的 `libmpv-2.dll` 为完整版哈希，`app.so`/`vela.exe` 哈希未变；用发布目录的 `libmpv-2.dll` 跑真实「头文字D」流探测：mpv 原生轨列出 3 条 PGS，`sid=1/2/3` 时 `current-tracks/sub/id=1/2/3`、`codec=hdmv_pgs_subtitle`、`selected=yes`，`subtitle errors: none`；同时 `setAudioTrack` 使 `audio-codec-name` 由 `pcm_s16le` 变 `ac3`，播放 `playing=true`、position 推进、duration 6532s。之前记录的「内嵌 PGS 无法渲染」限制已解决；`vela-data` 覆盖前后 29,002 个文件清单完全一致（仅替换 libmpv，未动用户数据）。注意 `flutter clean` 会删除 `build/windows/x64/libmpv/`，clean 后首次构建会重新解出裁剪版，需按 LIBMPV.md 再放回完整版；真实 exe 重启后请以画面确认 PGS 显示。
- **2026-12-28 构建自动恢复完整版 libmpv（换机/clean 防回退）**：新增 `desktop/windows/vela_libmpv.cmake` 并在 `desktop/windows/CMakeLists.txt` 引入：CMake 配置阶段检查 `build/windows/x64/libmpv-full/libmpv-2.dll` 的 SHA-256（完整版 `CD99C0F0…33CD46`），缺失/不匹配时自动下载 shinchiro 压缩包（31,733,282 字节，SHA-256 `7C147CB7…CB7994`）并校验解压；随后把 `PLUGIN_BUNDLED_LIBRARIES` 中的 media_kit 裁剪版条目换成该完整版，使 `runner\<Config>\libmpv-2.dll` 始终来自完整版；下载/解压/哈希校验失败会 `FATAL_ERROR` 让构建失败。验证：移走旧 `desktop/build/windows/x64`（含 `libmpv-full` 缓存）模拟全新机器，`flutter build windows --release` 133.2s exit 0，自动下载并解压校验，Release 与缓存 DLL 均为 121,627,648 字节 / `CD99C0F0…33CD46`，`cmake_install.cmake` 的 libmpv 安装项仅引用 `libmpv-full\libmpv-2.dll`；再次增量构建 13.2s 成功、压缩包 mtime 未变且 Release 仍为完整版；把裁剪版（29,764,622 字节 / `D5F0694B…`）放进缓存目录后重建 16s 成功并自动恢复为完整版。注意 media_kit 自己的 `build/windows/x64/libmpv/libmpv-2.dll` 仍可能保留裁剪版（只作头文件/导入库缓存），判断产物看 `runner\<Config>\libmpv-2.dll`；`flutter clean` 后首次构建会自动重新下载（约 31MB），无需按旧文档手工放三处。本次未改发布目录（其 `libmpv-2.dll` 已是完整版）。

- **2026-12-29 全客户端文字可选可复制**：根因：Flutter 的 `Text` 默认不可选中，客户端此前只有 8 处 `SelectableText`、没有 `SelectionArea`。修复：`desktop/lib/widgets.dart` 新增 `velaSelectionArea`（统一 `SelectionArea` + 中文右键菜单「复制 / 全选」）与 `velaPageRoute`（路由内容包一层选区）；`showAppDialog` 弹窗内容包选区；Shell 的顶栏、侧栏媒体库、5 个 tab 各自独立选区（避免 `IndexedStack` 隐藏 tab 与下层路由混入 Ctrl+A）；22 处 `MaterialPageRoute` 改走 `velaPageRoute`；播放器面板与两个根 `OverlayPortal`（全屏 / 窗口全屏）各自包选区；8 处 `SelectableText` 统一改回 `Text`（`settings_update_section_test` 相应断言改为 `find.text`）。验证：`flutter analyze` 23 条全部为 `material.dart` 弃用 info（22 条基线 + `test/selection_test.dart` 1 条，0 error / 0 warning）；`flutter test` 全量 213/213 通过（新增 `test/selection_test.dart` 17 条：拖选 + Ctrl+C、跨 Text 拖选、卡片内拖选不触发点击、右键中文菜单与全选、按钮 / Slider / 视频双击 / 顶栏 pan / 自绘右键 / TextField 不受影响、`velaPageRoute` 与 `showAppDialog` 的 Ctrl+A 隔离、嵌套选区、播放器 Focus 快捷键、根 OverlayPortal、IndexedStack 隐藏 tab 隔离）；`flutter build windows --release` 34.8s exit 0。已将新 `data\app.so`（8,209,368 字节，SHA-256 `2E18B8A8…0998B9`）覆盖到 `F:\Vela\Vela-0.0.1-windows-x64\data\app.so`（该目录其余文件与构建产物逐字节一致，未动 `vela-data` 与 `dist\` 发布包 / zip）；真实 exe 的鼠标拖选 / 右键菜单未实机验证（当前仅 `vela-server.exe` 在跑，客户端重启后生效）。**2026-12-29 11:10 拉取 `415970a`（独立模式同步改图片增量拉取）后重跑**：改动经 stash / fast-forward pull / stash pop 无冲突落在新 HEAD 上（该提交只改了 `admin/settings_tab.dart` 的同步文案与 server，文案已在管理区 tab 的选区内，无需额外适配）；`flutter analyze` 仍为 23 条 material 弃用 info（0 error / 0 warning）、`flutter test` 213/213 通过、`flutter build windows --release` 34.0s exit 0；已用重编的 `data\app.so`（8,209,368 字节，SHA-256 `6871839A…978D9B`）再次覆盖 `F:\Vela\Vela-0.0.1-windows-x64\data\app.so`（其余文件与构建产物逐字节一致）。本次只更新客户端 `app.so`；`415970a` 的 server 改动未重编 / 未部署，运行中的 `vela-server.exe` 仍是旧版。已知边界：mpv 渲染的字幕与视频画面、原生 Win32 提示框不可选；`showMenu` / `PopupMenuButton` / `DropdownButton` 菜单项、Tooltip、SnackBar 等瞬态浮层不在页面选区内；顶栏拖动区域的 pan 手势优先于拖选；`ContentTagBar` 折叠时被裁掉的标签仍会进入 Ctrl+A。

## v0.0.2 验证记录（2026-12-28，本次实施）

> 本节只记录实际执行过的结果。未执行的真实 GUI E2E 与发布链路见文末「未执行」。

| 项目 | 结果 |
| --- | --- |
| `desktop/scripts/package_release.ps1` 语法检查（`[System.Management.Automation.Language.Parser]::ParseFile`，Windows PowerShell 5.1） | 通过，0 个语法错误（7,880 tokens；脚本 non-ASCII 字节数为 0；985 行、59,882 字节，保持 LF 无 BOM） |
| 打包脚本逻辑验证（临时假构建） | 通过：75 项检查，覆盖默认/显式参数、从其他 cwd 调用、旧 dist 清理、tag/HEAD 本地校验各状态与安全发布提示、顶层 `bin\` 排除与自检拒绝、版本/pubspec/exe/server 不符、libmpv 校验失败、notes 超 32 KiB、`vela-data`/嵌套 `ffmpeg.exe`/Release 缺失等失败路径，以及失败后的输出清理（release-script 子代理临时 harness，跑完已清理） |
| 真实构建上运行 `package_release.ps1`（Windows PowerShell 5.1，`-OutDir` 默认 `dist`） | **exit 0，PASS**：`built_at=2026-12-28T08:48:34Z`；28 个 payload 文件，`installed_size=202,942,074` 字节；zip `83,662,751` 字节，SHA-256 `d32ffd322f6a0a1b4873bc0423b61141c3eb8190644c9386eb9da9842471a69f`；`latest.json` SHA-256 `ec199daf914d29eec0e33f807c2c72ec5ffe292fec9f62aa18da082c8525ea51`；自检重新读盘确认唯一顶层目录、manifest 在包根、28 个文件 size/SHA-256 全部匹配、无禁止条目（含顶层 `bin`）；与 `dist\SHA256SUMS.txt` 复核一致。`tag check: v0.0.2 is MISSING locally (HEAD 688ded806097)`：脚本只给出 `git tag` → `git rev-parse` → `git push` → `--verify-tag` 的安全步骤，**未打印可直接执行的 `gh release create`**，并警告工作区有未提交改动；未上传/未发布 |
| `go test -count=1 ./updater/...`、`go vet ./updater/...`、`gofmt -l .`（在 `updater/`） | `go test`：`ok github.com/neodeng23/Vela/updater 13.876s`（10 个测试文件、102 个 Test 函数，含子测试）；`go vet`：exit 0；`gofmt -l .`：空。覆盖版本/计划校验（两阶段校验与替换前失败重启规则）、包清单、zip 安全解压与 `copyZipEntry` 声明长度限流/坏包与环境 I/O 分类、备份/交换/回滚（`backupManagedProgram` 中途失败时已移动条目自动移回且清空本次 backup；`prepared` 的 `active-token` 非破坏性部分恢复、失败保留 phase 重试）、`applyLocked` 成功/失败/回滚/超时状态机（fake OS 边界；启动前断言 `starting` 与 `transaction=launched`）、`--recover`/`--rollback`、互斥量先于 pending 且持锁时不读坏 pending/不写 result/不删 pending、互斥量命名跨语言固定向量；真实 Windows 进程测试覆盖父进程等待（超时后退出、不存在的 PID、不同镜像）与同目录进程枚举/排除（非 Windows skip）。`server/job_windows.go` 的 Job Object 与按镜像路径结束进程/7788 绑定仍无完整真实进程级自动化测试，列入复制目录 E2E。另：本次构建后的 `bin\vela-updater.exe` 在空临时目录执行 `--recover --app-dir <temp>` 真实冒烟，exit 0，生成 `result.json`（`status=not_applied`）与 `updater.log`，临时目录已清理 |
| `go vet ./core/... ./server/...`、`go test -count=1 ./core/... ./server/...` | `go vet`：exit 0；`server`：`ok github.com/neodeng23/Vela/server 2.499s`；`core` 除 `core/transcode` 外全部通过，`core/transcode` 的既有测试 `TestExecCapturesStderr` 因本机无 `/bin/sh` 失败（`exec: "/bin/sh": executable file not found in %PATH%`），与本次改动无关（未改 `core/`） |
| `flutter analyze`（Flutter 3.50.4 / Dart 3.14.4，本机 `F:\flutter`） | `21 issues found`，全部为既有的 `material.dart` 弃用 info（20 条既有 + `test/ui_probe_test.dart` 1 条），**0 error / 0 warning**；新增 `settings_update_section.dart` 的 material info 已用 `// ignore: deprecated_member_use` 抑制，基线维持 21 |
| `flutter test`（全量） | `00:09 +193: All tests passed!`：既有 12 个 + 更新器相关 181 个（version 10、manifest 20、service 40、installer 18、handshake/controller 72、settings widget 20、mutex 契约 1）。测试使用本地 `HttpServer(127.0.0.1:0)`、临时目录与注入的 `freeSpace`，不访问外网/真实安装目录/真实 helper |
| `flutter build windows --release` | exit 0，37.6s，`√ Built build\windows\x64\runner\Release\vela.exe`；`vela.exe` `ProductVersion=0.0.2+2`、`FileVersion=0.0.2+2`；`libmpv-2.dll` 实测 `121,627,648` 字节、SHA-256 `cd99c0f06abd0090a4d216f24755aefa2d7cc594b623959dce961dc52333cd46`（完整版）；本次构建后用最终代码重新打包，上表哈希为最终产物 |
| 复制目录 E2E、v0.0.1 手动升级、真实 GUI 启动/握手/回滚/超时、真实 GitHub 下载链路（302/Range/206/续传/哈希）、draft 上传与发布后验证 | **未执行**：在发布机/发布前执行；步骤与验收按 `desktop/scripts/package_release.ps1` 打印的提示与上面「发布打包」节。当前 `dist\` 仅为本地打包产物，未上传、未发布 |