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
├── lib/
│   ├── main.dart          启动：media_kit / window_manager / 模式选择
│   ├── theme.dart         设计 token（对齐 web 端）
│   ├── models.dart        API JSON 模型
│   ├── api.dart           HTTP/JSON 客户端（dart:io，支持自签 HTTPS）
│   ├── app_paths.dart     工具目录/data 路径（平台可执行文件同级）
│   ├── config.dart        模式/地址（<工具目录>\vela-data\desktop.json，纯文件 JSON）
│   ├── standalone.dart    启动/停止随包 vela-server.exe
│   ├── shell.dart         无边框顶栏 + 首页/搜索/设置 tab + 关窗清理
│   ├── widgets.dart       窗口按钮、海报网格、常用组件
│   ├── track_selection.dart 详情卡片与播放器共用的音轨/字幕选择状态
│   └── pages/
│       ├── setup_page.dart    首次启动：连接后端 / 独立模式
│       ├── home_page.dart     继续观看 + 媒体库 + 最近添加
│       ├── library_page.dart  海报墙（排序 + 60/页无限滚动）
│       ├── search_page.dart   搜索标题 / 编号
│       ├── work_page.dart     详情 + 媒体源文件 + 字幕/音轨选择
│       ├── player_page.dart   media_kit 播放（plan range/remux/HLS + 续播 + 进度保存）
│       └── settings_page.dart 模式/地址切换、打开管理区/VR 页
└── windows/               Windows runner（无边框窗口：WM_NCCALCSIZE）+ vela_libmpv.cmake（自动恢复完整版 libmpv）
```

## 构建（Windows，Windows PC）

前置：Flutter 3.50.4+、Visual Studio 2022（Desktop development with C++）+ Windows SDK。

```powershell
# 在仓库根目录
cd desktop
flutter pub get
flutter analyze          # 可选
flutter build windows --release
```

产物在 `desktop\build\windows\x64\runner\Release\`（`vela.exe`、`flutter_windows.dll`、`data\`、各插件 dll）。

首次构建或 `flutter clean` 后，`flutter build windows --release` 会在配置阶段自动下载并校验完整版 `libmpv-2.dll`（约 31MB，需要访问 GitHub；逻辑见 `windows/vela_libmpv.cmake` 与 `windows/LIBMPV.md`），下载或校验失败会直接让构建失败，不会退回 media_kit 自带的裁剪版。

### 准备独立模式文件

把下面两个 exe 复制到 `Release\` 目录（和 `vela.exe` 同目录）：

- `vela-server.exe`：仓库根目录 `go build -o bin\vela-server.exe .\server`
  （或 Mac 上 `make build-win` 生成 `bin/vela-server.exe`，注意 `bin/` 不入库）
- `ffmpeg.exe`：Windows 版 ffmpeg（`vela-server.exe` 通过 PATH / 同目录查找 ffmpeg，客户端启动时会把
  `vela.exe` 所在目录加进子进程 PATH，用于 probe 与转码；没有 ffmpeg 时直放/remux 不受影响）

也可以只拷 `vela.exe` 那套文件 + `vela-server.exe` 直接跑（连接模式不需要 ffmpeg）。

## 验证状态与已知限制

- 已在 macOS 上用 Flutter 3.47.2 跑过 `flutter pub get`、`flutter analyze`（0 issue）、`flutter test`（4/4，模型/地址解析），并用 `ApiClient` 对真后端做过冒烟（库/列表/详情/plan 解析）。
- （早期状态）Windows 编译需在 Windows PC 上做（macOS 主机不能 `flutter build windows`）；首次编译已于 2026-12-25 通过，GUI/播放实跑仍待 neo。
- 窗口关闭时若独立模式的 server 是本客户端拉起的，会随客户端一起结束（`onWindowClose`）。
- **2026-12-25 Windows PC 首次 Windows 编译通过**：`flutter build windows --release` 67.4s exit 0（Flutter 3.47.2 + VS BuildTools 2022 17.14 + Win10 SDK 10.0.26100）；产物及 `vela-server.exe`/`ffmpeg.exe`/`ffprobe.exe` 已放到 `D:\Vela\output`（vela.exe sha256 `16fcd700…9acecf`；vela-server.exe 由 Mac 交叉编译，含 Windows 文件锁实现 `core/scrape/slot_lock_windows.go`）。
- 播放器用 media_kit 自带控件；顶栏已接音轨/字幕切换菜单（`player.stream.tracks` → `setAudioTrack`/`setSubtitleTrack`），外挂字幕未接；桌面端管理区仍在浏览器 `/admin`。
- Windows 上的 GUI 实际运行（连 Mac 后端 / 独立模式拉起 `vela-server.exe` / 播放）待 neo 在 Windows PC 上实跑验证。
- **2026-12-25 晚重编（`69cbb88`）**：去掉 shared_preferences，配置落 `<exe dir>\vela-data\desktop.json`；runner `main.cpp` 把 TMP/TEMP/TMPDIR 指到 `<exe dir>\vela-data\tmp`；独立模式 `--data`/日志也在 `vela-data`。Windows PC：`flutter pub get` / analyze 0 issue / test 5/5 / `flutter build windows --release` 34.0s exit 0；`vela.exe` sha256 `406804C4…52E2F` 已复制到 `D:\Vela\output`。`vela-server.exe`（69cbb88）不传 `--data` 实测在 `D:\Vela\output\vela-data` 建 vela.db/tmp，`C:\Users\...\AppData\Roaming\Vela` 不存在。文档监听已删除（手动扫描 + 定时扫描），Gfriends 索引预置在 `D:\Vela\output\vela-data\gfriends\gfriends-filetree.json`，缺失时自动从 GitHub 下载。GUI 仍未实跑。
- **2026-12-28 升级 Flutter 3.50.4（修复播放器点击进度条跳播闪退）**：根因是 Flutter 3.47.2 在 pushed route 中的 Slider 序列化出孤儿语义节点，引擎 `ui::AXTree::Unserialize` 拒绝更新后无障碍树冻结，后续 reparenting 更新在 `AccessibilityBridge::CreateRemoveReparentedNodesUpdate` 空指针崩溃（上游 flutter/flutter#190357；修复 PR #193372，CP-stable #198077，已进入 3.50.3+）。改为 Flutter 3.50.4（Dart 3.14.4）构建，`pubspec.yaml` 约束与构建前置同步提升到 3.50.4+；`pubspec.lock` 随 SDK 更新 `test_api 0.7.14` 并新增传递依赖 `listen 1.0.1`，`windows/flutter/generated_plugin*` 由工具重新生成。验证：`flutter analyze` 仅 20 条 `material.dart` 弃用 info（无 error/warning）、`flutter test` 12/12 通过、`flutter build windows --release` 108.5s 成功；UIA 对照：3.47.2 打开播放器后语义树冻结（无 Slider/控制按钮），3.50.4 立即出现进度/音量 Slider 与控制按钮，真实鼠标点击进度条中点跳到 54:24（服务端 progress 更新为 3264s、stream-stats 持续拉流），又分别点击 10%/80%/45%（10:54 / 1:27:00 / 48:33）均正常，进程无崩溃、无新 dump；收起/重开播放器语义树正常刷新。残留风险：更进一步的嵌套 reparenting 修复（flutter/flutter#195448）目前只在 master，3.50.4 未包含；窗口全屏/全屏（OverlayPortal 重挂载）路径本次未完成有效验证。本次仅改代码与记录，未更新发布目录产物。
- **2026-12-28 窗口全屏保留顶栏**：播放器「窗口全屏」（W/按钮）的 OverlayPortal 由 `Positioned.fill` 改为从 `velaTopBarHeight`（48）起铺到窗口底部，顶栏（VELA/导航/最小化/最大化/关闭）保持可见可点，播放器仍盖住侧栏与详情页；「全屏」（F）仍为整窗 + OS 全屏。验证：`flutter analyze` 仅原有 20 条 `material.dart` 弃用 info、`flutter test` 12/12 通过、`flutter build windows --release` 91.6s 成功；临时 widget 测试（真实 PlayerPanel + 根 OverlayPortal，按 W 进入窗口全屏）断言退出胶囊位于顶栏下方且顶栏仍可点击，通过后已删除；真实 exe 的鼠标点按未验证（CUA 授权超时）。本次仅改代码与记录，未更新发布目录产物。
- **2026-12-28 音轨/字幕选择修复 + 详情卡片入口 + 去掉详情页 VR 按钮**：根因：① 旧 `_selectAudio` 用 `t.id == '${ordinal+1}' || t.id == '$ordinal'` 猜 mpv 原生音轨 id，选 ordinal=1 时先命中 id `1`（pcm）仍选第 1 条；真实流探测（文件 3263，`/api/files/3263/tracks`：ordinal0=`a_pcm/int/lit`、ordinal1=`ac3`；mpv 原生 audio id 1=pcm_s16le、2=ac3）确认服务端 ordinal 应按「原生轨道过滤 auto/no 后的顺序」映射 `native[ordinal]`，实测 `setAudioTrack(native[1])` 后 mpv `audio-codec-name` 由 pcm_s16le 变为 ac3。② 旧 `_mpvSubtitleSid` 按 codec+lang/title 匹配，头文字D 两条 chi PGS 元数据相同永远命中 id 1；改为同样按 ordinal 取原生字幕。③ 窗口全屏层挂在根 Overlay，旧 `PopupMenuButton`（`useRootNavigator` 默认 false）的菜单路由压在嵌套 Navigator 上被全屏层盖住 → 全屏点音轨/字幕没菜单；改为 `useRootNavigator: true`（详情卡片 `showMenu` 也走 `useRootNavigator: true`）。④ 控制条 2.6s 自动隐藏会卸载 `PopupMenuButton`，`showButtonMenu()` 的 `.then` 里 `if (!mounted) return` 丢弃选中 → 菜单打开期间冻结自动隐藏（`_menuOpen`），菜单关闭后重新计时。⑤ 旧保存关闭字幕发 `subtitleOrdinal: -1`，服务端 `handlePutPlayTracks` 只收 0–63/null 返回 400 被吞掉；现在关闭传 null。改动：新增 `desktop/lib/track_selection.dart`：`TrackSelection`（详情与播放器共享；加载 `/tracks`、按进度/默认字幕语言恢复、选择即通知并保存）与共用菜单 builder（子项按 `1.` 编号、图形字幕标注、`●` 选中标记）；`api.dart` 的 `saveTrackPrefs.subtitleOrdinal` 改可空；`player_page.dart` 删除旧轨道状态/匹配/保存逻辑，`_applyTracksToPlayer` 在打开完成与 native tracks 事件时把选择套到 mpv（字幕关闭→`SubtitleTrack.no()`、内嵌→`native[ordinal]`、外挂→`SubtitleTrack.uri`）；`work_page.dart` 删除「在浏览器中打开 VR」按钮、`_openVr` 与 `url_launcher` import，「编辑字段」右边新增「字幕」「音轨」按钮（`_DetailTrackMenu`，与播放器共用菜单项与 `TrackSelection`；无字幕/单音轨时禁用；播放/切换文件/收起播放器同步目标文件）。README 同步去掉详情页 VR 入口描述。验证：`flutter analyze` 21 条 `material.dart` 弃用 info（原 20 条 + 新增 `track_selection.dart` 同一条，无 error/warning）；`flutter test` 12/12 通过。临时 widget 测试（真实 media_kit Player + `VideoController` + 根 OverlayPortal + 合成多轨 MKV；通过后已删除）：窗口全屏下打开音轨菜单，停留 3s（>2.6s）菜单仍在且按钮未卸载，点 `2. chi · ac3` 后 `audioOrdinal=1`、保存 `{audio:1, subtitle:0}`；字幕菜单显示 `● 1. chi（图形字幕）`、`2. chi（图形字幕）`、`3. hdmv_pgs_subtitle（图形字幕）`，点第 2 条后 `emb-1`、保存 `subtitle=1`；点「关闭」保存 `subtitle=null`；再次打开音轨显示 `● 2. chi · ac3`；Esc 关菜单/退窗口全屏正常。临时 widget 测试（`WorkDetailPage` + `_FakeApi` 按真实 3178 数据形状；通过后已删除）：「继续播放 → 编辑字段 → 字幕 → 音轨」同一行且依次靠右，`在浏览器中打开 VR` 不存在；字幕菜单默认选中第 1 条中文 PGS，选第 2 条保存 `audio:0,subtitle:1`，再选 ac3 保存 `audio:1,subtitle:1`，重开菜单选中标记跟随，关闭字幕保存 `subtitle:null`。真实流探测（头文字D 文件 3263）：外挂 SRT 可 `sub-add` 并选到 `sid=4`；**既有局限（非本次引入）**：随包 libmpv（2023-09-24）不带位图字幕解码器，mpv 日志 `Could not open libavcodec subtitle decoder` / `Could not find subtitle decoder for format 'hdmv_pgs_subtitle'`，真实流选 3 条内嵌 PGS 时 mpv `sid` 仍为 `no`、无法渲染，文本/外挂字幕不受影响；本次未改 libmpv/转码路径。发布目录 `F:\Vela\Vela-0.0.1-windows-x64` 已覆盖：`vela.exe`（sha256 `03CAFAE3…C973E`）、13 个运行时 DLL、`data\`（`app.so` 7,848,920 bytes sha256 `5F55CBD3…C105C` + flutter_assets + icudtl.dat，共 10 文件），与构建产物 SHA-256 全一致；未复制 build 下 `vela-data`；发布目录 `vela-data` 覆盖前后 28,986 个文件（路径/大小/mtime/SHA-256）清单完全一致，`desktop.json`/`desktop_state.json`/`player_prefs.json` 哈希未变，`play_progress` 3178 行仍为 `5260/6532/0/0`；保留 `vela-server.exe`、`README.md`、`dartjni.dll`、`native_assets.json`，未更新 zip、未重编 server。真实 exe 的鼠标操作待完全退出旧进程并重启 `vela.exe` 后验证（当前运行进程仍为旧镜像）。
- **2026-12-28 恢复完整版 libmpv，内嵌 PGS 图形字幕可解码**：按 `desktop/windows/LIBMPV.md` 把随包裁剪版（30MB，2023-09-24，缺 libavcodec 位图字幕解码器与 TrueHD 解码器）换回文档指定的官方 shinchiro 完整版 `libmpv-2.dll`（121,627,648 字节，sha256 `CD99C0F0…33CD46`，mpv `v0.42.0-5-g55d3feb45`；与文档记录哈希一致），已放回三处：`build/windows/x64/libmpv/`、`build/windows/x64/runner/Release/`、发布目录 `F:\Vela\Vela-0.0.1-windows-x64\`。验证：`flutter build windows --release` 成功（12.0s）且 Release 的 `libmpv-2.dll` 为完整版哈希，`app.so`/`vela.exe` 哈希未变；用发布目录的 `libmpv-2.dll` 跑真实「头文字D」流探测：mpv 原生轨列出 3 条 PGS，`sid=1/2/3` 时 `current-tracks/sub/id=1/2/3`、`codec=hdmv_pgs_subtitle`、`selected=yes`，`subtitle errors: none`；同时 `setAudioTrack` 使 `audio-codec-name` 由 `pcm_s16le` 变 `ac3`，播放 `playing=true`、position 推进、duration 6532s。之前记录的「内嵌 PGS 无法渲染」限制已解决；`vela-data` 覆盖前后 29,002 个文件清单完全一致（仅替换 libmpv，未动用户数据）。注意 `flutter clean` 会删除 `build/windows/x64/libmpv/`，clean 后首次构建会重新解出裁剪版，需按 LIBMPV.md 再放回完整版；真实 exe 重启后请以画面确认 PGS 显示。
- **2026-12-28 构建自动恢复完整版 libmpv（换机/clean 防回退）**：新增 `desktop/windows/vela_libmpv.cmake` 并在 `desktop/windows/CMakeLists.txt` 引入：CMake 配置阶段检查 `build/windows/x64/libmpv-full/libmpv-2.dll` 的 SHA-256（完整版 `CD99C0F0…33CD46`），缺失/不匹配时自动下载 shinchiro 压缩包（31,733,282 字节，SHA-256 `7C147CB7…CB7994`）并校验解压；随后把 `PLUGIN_BUNDLED_LIBRARIES` 中的 media_kit 裁剪版条目换成该完整版，使 `runner\<Config>\libmpv-2.dll` 始终来自完整版；下载/解压/哈希校验失败会 `FATAL_ERROR` 让构建失败。验证：移走旧 `desktop/build/windows/x64`（含 `libmpv-full` 缓存）模拟全新机器，`flutter build windows --release` 133.2s exit 0，自动下载并解压校验，Release 与缓存 DLL 均为 121,627,648 字节 / `CD99C0F0…33CD46`，`cmake_install.cmake` 的 libmpv 安装项仅引用 `libmpv-full\libmpv-2.dll`；再次增量构建 13.2s 成功、压缩包 mtime 未变且 Release 仍为完整版；把裁剪版（29,764,622 字节 / `D5F0694B…`）放进缓存目录后重建 16s 成功并自动恢复为完整版。注意 media_kit 自己的 `build/windows/x64/libmpv/libmpv-2.dll` 仍可能保留裁剪版（只作头文件/导入库缓存），判断产物看 `runner\<Config>\libmpv-2.dll`；`flutter clean` 后首次构建会自动重新下载（约 31MB），无需按旧文档手工放三处。本次未改发布目录（其 `libmpv-2.dll` 已是完整版）。
