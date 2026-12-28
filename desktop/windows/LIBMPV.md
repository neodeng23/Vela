# Windows 播放器的 libmpv 必须用完整版

`media_kit_libs_windows_video` 自带的 `libmpv-2.dll`（约 30MB，2023-09-24 构建）是**裁剪版**：

- 没有 libavcodec 的位图字幕解码器 → `hdmv_pgs_subtitle`（PGS）永远解不出来（日志：
  `sub/lavc: Could not open libavcodec subtitle decoder` / `Could not find subtitle decoder for format 'hdmv_pgs_subtitle'`）
- 没有 `truehd` 解码器 → Dolby TrueHD 音轨直接失败（`ad: Failed to initialize a decoder for codec 'truehd'`）

## 自动恢复（2026-12-28 起）

`desktop/windows/CMakeLists.txt` 引入 `desktop/windows/vela_libmpv.cmake`，构建时自动完成：

1. CMake 配置阶段检查 `desktop/build/windows/x64/libmpv-full/libmpv-2.dll` 的 SHA-256 是否为
   `cd99c0f06abd0090a4d216f24755aefa2d7cc594b623959dce961dc52333cd46`；缺失或不匹配时，
   下载官方 shinchiro 构建并校验（压缩包 31,733,282 字节，SHA-256
   `7c147cb7ceaba717414e782ef4398de728f679db6e86daaa8aeb175670cb7994`）：
   https://github.com/shinchiro/mpv-winbuild-cmake/releases/download/20261108/mpv-dev-x86_64-20261108-git-55d3feb45c.7z
   解压出的 `libmpv-2.dll`：121,627,648 字节，SHA-256
   `cd99c0f06abd0090a4d216f24755aefa2d7cc594b623959dce961dc52333cd46`（mpv `v0.42.0-5-g55d3feb45`）。
2. 在 `PLUGIN_BUNDLED_LIBRARIES` 中移除 media_kit 自带的 `libmpv-2.dll`，换成缓存中的完整版。
   最终打包进 `build/windows/x64/runner/<Config>/libmpv-2.dll` 的是完整版（Debug/Profile/Release 同一规则）。
3. 下载、解压或 SHA-256 校验任一失败都会 `FATAL_ERROR` 让构建失败，不会悄悄退回裁剪版。

因此 `flutter build windows --release` 在全新 clone、新机器、`flutter clean` 之后都会自动拿到完整版；
首次构建需要联网访问 GitHub（约 31MB），之后增量构建复用缓存，不会重复下载。

注意：

- `build/windows/x64/libmpv/libmpv-2.dll` 是 media_kit 自己解压的裁剪版缓存（用于提供头文件/导入库，构建后可能仍是 30MB），**不要用它的哈希判断产物**；看 `runner/<Config>/libmpv-2.dll`。
- `flutter clean` 会删除 `build/windows/x64/`（含 `libmpv-full/` 缓存），下次构建会自动重新下载完整版。
- 离线/手动兜底：构建前把完整版 `libmpv-2.dll`（SHA-256 匹配）放到
  `desktop/build/windows/x64/libmpv-full/libmpv-2.dll`，或把完整压缩包放到
  `desktop/build/windows/x64/libmpv-full/mpv-dev-x86_64-20261108-git-55d3feb45c.7z`，
  配置时会校验并复用，不再联网。
- 发布目录（本机 `F:\Vela\Vela-0.0.1-windows-x64\`；历史文档中的 `D:\Vela\output` 为旧路径）不在构建步骤内：
  仍需把 `runner\Release\` 的 `vela.exe`、DLL 与 `data\` 复制过去，并保留发布目录自己的
  `vela-data\`、`vela-server.exe` 等。复制后确认发布目录的 `libmpv-2.dll` 也是 121,627,648 字节 /
  `cd99c0f0…33cd46`。

## 验证

- **2026-12-28 自动恢复首次验证**（把旧 `desktop/build/windows/x64` 移走，模拟全新构建目录 / 新机器）：
  - `flutter build windows --release` 133.2s 成功；自动下载并校验压缩包（SHA-256 `7c147cb7…cb7994`），缓存与 `Release\libmpv-2.dll` 均为 121,627,648 字节 / `cd99c0f0…33cd46`；`cmake_install.cmake` 的 libmpv 安装项只引用 `libmpv-full\libmpv-2.dll`。
  - 再跑一次增量构建 13.2s 成功，压缩包修改时间未变（未重新下载），`Release\libmpv-2.dll` 仍为完整版。
  - 把裁剪版（29,764,622 字节 / `d5f0694b…`）拷进 `libmpv-full\libmpv-2.dll` 后重新构建，16s 成功并自动从已校验压缩包恢复缓存与 `Release\libmpv-2.dll` 为完整版。
- 同一完整版 DLL 此前已用真实「头文字D」流验证：3 条内嵌 PGS 均可选中解码
  （`sid=1/2/3`、`current-tracks/sub=*hdmv_pgs_subtitle`、无 subtitle decoder 报错）；
  音轨 `pcm_s16le → ac3` 与播放推进正常。
- 验证方法：直接看 `build/windows/x64/runner/Release/libmpv-2.dll` 的大小与 SHA-256；完整版约 121MB /
  `cd99c0f0…33cd46`，裁剪版约 30MB / `d5f0694b…`。不要用 `grep` 判断（字符串来自 matroska 映射表）。
