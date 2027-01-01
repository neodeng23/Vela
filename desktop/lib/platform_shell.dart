import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:window_manager/window_manager.dart';

import 'shell_platform.dart';
import 'theme.dart';

/// Platform-facing shell services. Windows and Android differ in exactly
/// three places — window chrome, full-screen mechanics and the drag region —
/// and every other file goes through this one instead of touching
/// window_manager directly. On Android, window_manager has no implementation
/// (its pubspec declares linux/macOS/windows only) so calling it throws
/// MissingPluginException; these helpers keep the call sites platform-neutral.
///
/// Which shell is active lives in shell_platform.dart (no Flutter imports);
/// this file re-exports the switch for the many call sites that already
/// import platform_shell.
export 'shell_platform.dart'
    show isAndroidShell, useAndroidShell, resetShellPlatform;

/// OS-level full screen. Windows: borderless window goes full screen through
/// window_manager. Android: force landscape + immersive (hide status and
/// navigation bars); leaving restores the app's default orientation.
Future<void> setShellFullScreen(bool entering) async {
  if (isAndroidShell) {
    if (entering) {
      await SystemChrome.setPreferredOrientations([
        DeviceOrientation.landscapeLeft,
        DeviceOrientation.landscapeRight,
      ]);
      await SystemChrome.setEnabledSystemUIMode(SystemUiMode.immersiveSticky);
    } else {
      await SystemChrome.setPreferredOrientations([
        DeviceOrientation.portraitUp,
        DeviceOrientation.portraitDown,
        DeviceOrientation.landscapeLeft,
        DeviceOrientation.landscapeRight,
      ]);
      await SystemChrome.setEnabledSystemUIMode(SystemUiMode.edgeToEdge);
    }
    return;
  }
  await windowManager.setFullScreen(entering);
}

/// Restore whatever [setShellFullScreen] changed, swallowing errors so it is
/// safe to call from dispose().
Future<void> resetShellFullScreen() async {
  if (isAndroidShell) {
    try {
      await setShellFullScreen(false);
    } catch (_) {}
    return;
  }
  try {
    await windowManager.setFullScreen(false);
  } catch (_) {}
}

/// Minimize / maximize / close buttons for the borderless Windows window.
/// Android has no window chrome.
Widget shellWindowControls() {
  if (isAndroidShell) return const SizedBox.shrink();
  return const WindowControls();
}

/// Wraps the top bar's empty area so dragging moves the window and
/// double-click maximizes. Buttons must stay outside this wrapper (the
/// double-tap recognizer delays their taps). Android: no window to drag.
Widget shellDragArea({required Widget child}) {
  if (isAndroidShell) return child;
  return DragToMoveArea(child: child);
}

/// Whether the shell has an OS window the user can close (Android back
/// navigation pops routes instead; the OS kills the activity).
bool get shellHasWindowClose => !isAndroidShell;

/// Window minimize / maximize / close buttons for the borderless window.
class WindowControls extends StatelessWidget {
  const WindowControls({super.key});

  @override
  Widget build(BuildContext context) {
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        _WindowButton(
          icon: Icons.remove,
          tooltip: '最小化',
          onTap: () => windowManager.minimize(),
        ),
        _WindowButton(
          icon: Icons.crop_square,
          tooltip: '最大化 / 还原',
          onTap: () async {
            if (await windowManager.isMaximized()) {
              await windowManager.unmaximize();
            } else {
              await windowManager.maximize();
            }
          },
        ),
        _WindowButton(
          icon: Icons.close,
          tooltip: '关闭',
          hoverColor: VelaColors.accent,
          onTap: () => windowManager.close(),
        ),
      ],
    );
  }
}

class _WindowButton extends StatefulWidget {
  const _WindowButton({
    required this.icon,
    required this.tooltip,
    required this.onTap,
    this.hoverColor,
  });

  final IconData icon;
  final String tooltip;
  final VoidCallback onTap;
  final Color? hoverColor;

  @override
  State<_WindowButton> createState() => _WindowButtonState();
}

class _WindowButtonState extends State<_WindowButton> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    return Tooltip(
      message: widget.tooltip,
      waitDuration: const Duration(milliseconds: 600),
      child: MouseRegion(
        onEnter: (_) => setState(() => _hover = true),
        onExit: (_) => setState(() => _hover = false),
        child: GestureDetector(
          behavior: HitTestBehavior.opaque,
          onTap: widget.onTap,
          child: Container(
            width: 44,
            height: 48,
            color: _hover
                ? (widget.hoverColor ?? VelaColors.surface2)
                : Colors.transparent,
            child: Icon(widget.icon, size: 16, color: VelaColors.fg),
          ),
        ),
      ),
    );
  }
}
