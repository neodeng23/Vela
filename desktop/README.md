# Vela Windows 客户端

Flutter Windows + media_kit（libmpv）原生客户端，双模：

- **连接后端**：填 Mac 后端地址（`http://<mac>:7788` 或 `https://<mac>:7789`）
- **独立模式**：客户端在本机拉起随包的 `vela-server.exe`（`127.0.0.1:7788`），数据存
  工具目录下的 `vela-data\`（与 `vela.exe` 同级的 `vela-data\vela.db`、`images/`、`cache/` 等），`vela-server.log` 也在那里
- **Windows 数据规则**：所有持久数据都在工具目录 `vela-data\` 内（含桌面端 `desktop.json`、Gfriends 索引 `vela-data\gfriends\gfriends-filetree.json`、临时文件 `vela-data\tmp\`），不写 `%APPDATA%` / C 盘

VR 入口在详情页「在浏览器中打开 VR」，用系统默认浏览器打开 `<base>/vr/<workId>`；壳内不画 WebXR。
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
│   └── pages/
│       ├── setup_page.dart    首次启动：连接后端 / 独立模式
│       ├── home_page.dart     继续观看 + 媒体库 + 最近添加
│       ├── library_page.dart  海报墙（排序 + 60/页无限滚动）
│       ├── search_page.dart   搜索标题 / 编号
│       ├── work_page.dart     详情 + 媒体源文件 + VR 入口
│       ├── player_page.dart   media_kit 播放（plan range/remux/HLS + 续播 + 进度保存）
│       └── settings_page.dart 模式/地址切换、打开管理区/VR 页
└── windows/               Windows runner（无边框窗口：WM_NCCALCSIZE）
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
