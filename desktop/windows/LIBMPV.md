# Windows 播放器的 libmpv 必须用完整版

`media_kit_libs_windows_video` 自带的 `libmpv-2.dll`（约 30MB，2023-09-24 构建）是**裁剪版**：

- 没有 libavcodec 的位图字幕解码器 → `hdmv_pgs_subtitle`（PGS）永远解不出来（日志：
  `sub/lavc: Could not open libavcodec subtitle decoder` / `Could not find subtitle decoder for format 'hdmv_pgs_subtitle'`）
- 没有 `truehd` 解码器 → Dolby TrueHD 音轨直接失败（`ad: Failed to initialize a decoder for codec 'truehd'`）

所以每次 `flutter build windows --release` 之后，必须把完整版 `libmpv-2.dll` 换进去：

- 来源（官方 shinchiro 构建，含完整 ffmpeg 解码器）：
  https://sourceforge.net/projects/mpv-player-windows/files/libmpv/mpv-dev-x86_64-20261108-git-55d3feb45c.7z
- 解压出来的 `libmpv-2.dll`（121,627,648 字节）sha256：
  `cd99c0f06abd0090a4d216f24755aefa2d7cc594b623959dce961dc52333cd46`
- 放三处（缺一不可，前两处让 Flutter build/clean 后仍是完整版）：
  1. `desktop/build/windows/x64/libmpv/libmpv-2.dll`（Flutter 链接/拷贝源）
  2. `desktop/build/windows/x64/runner/Release/libmpv-2.dll`
  3. 发布目录的 `libmpv-2.dll`（本机为 `F:\Vela\Vela-0.0.1-windows-x64\libmpv-2.dll`；历史文档中的 `D:\Vela\output` 为旧路径）
- 验证：`grep -a -c hdmv_pgs_subtitle`？不靠谱（字符串来自 matroska 映射表）。
  直接用 python ctypes 加载 dll 跑一小段 mpv 日志，或看 dll 大小（完整版 ~121MB / 裁剪版 ~30MB）。
- 注意 `flutter clean` 会删掉 `build/windows/x64/libmpv/`，clean 后要重新放一份再 build。
- 2026-12-28 已按本文档放回完整版（sha256 `CD99C0F0…33CD46`）并用真实「头文字D」流验证：3 条内嵌 PGS 均可选中解码（`sid=1/2/3`、`current-tracks/sub=*hdmv_pgs_subtitle`、无 subtitle decoder 报错），音轨 `pcm_s16le → ac3` 与播放推进正常。`flutter build` 会把 `build/windows/x64/libmpv/` 里的 dll 拷到 Release，放回后重新 build 不会退回裁剪版；只有 `flutter clean` 后才会重新解出裁剪版。
