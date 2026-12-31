import 'dart:async';

import 'package:flutter/gestures.dart' show PointerDeviceKind;
import 'package:flutter/widgets.dart';

import 'player_gestures.dart';

/// What the touch layer may do to the player. Implemented by PlayerPanel.
class PlayerTouchHost {
  const PlayerTouchHost({
    required this.positionSeconds,
    required this.durationSeconds,
    required this.isPlaying,
    required this.seekTo,
    required this.togglePlay,
    required this.setRate,
    required this.currentRate,
    required this.volume,
    required this.setVolume,
    required this.controlsVisible,
    required this.setControlsVisible,
    required this.pokeControls,
    this.volumeSwipeEnabled,
  });

  final double Function() positionSeconds;
  final double Function() durationSeconds;
  final bool Function() isPlaying;
  final Future<void> Function(double seconds) seekTo;
  final Future<void> Function() togglePlay;
  final Future<void> Function(double rate) setRate;
  final double Function() currentRate;
  final double Function() volume;
  final Future<void> Function(double volume) setVolume;
  final bool Function() controlsVisible;
  final void Function(bool visible) setControlsVisible;
  final void Function() pokeControls;

  /// Right-half vertical swipe adjusts volume only when this is true (web:
  /// fullscreen only — otherwise a vertical drag scrolls the page under an
  /// inline player). Null = always enabled.
  final bool Function()? volumeSwipeEnabled;
}

/// Transparent full-bleed layer over the video implementing the Vela touch
/// gestures (same rules as web `useGestures.ts`): single tap toggles the
/// control bar, double tap in the outer 35% seeks ±10s / centre toggles play,
/// horizontal swipe seeks by a quantised fraction of the duration (committed
/// on release, previewed in a HUD while dragging), 500ms hold plays at 2×,
/// vertical swipe on the right half adjusts volume.
///
/// Built on raw pointer events (not GestureDetector): tap vs double-tap vs
/// long-press vs drag share one state machine, and the gesture arena would
/// make them fight.
class PlayerTouchLayer extends StatefulWidget {
  const PlayerTouchLayer({
    super.key,
    required this.host,
    required this.child,
    this.enabled = true,
  });

  final PlayerTouchHost host;
  final Widget child;
  final bool enabled;

  @override
  State<PlayerTouchLayer> createState() => _PlayerTouchLayerState();
}

class _TouchGesture {
  _TouchGesture({
    required this.pointer,
    required this.x,
    required this.y,
    required this.w,
    required this.h,
    required this.from,
    required this.volume,
    required this.controlsWereVisible,
  });
  final int pointer;
  final double x, y, w, h;
  final double from;
  final double volume;
  final bool controlsWereVisible;
  TouchAxis axis = TouchAxis.none;
  bool moved = false;
  double? to;
  double? rate;
}

class _PlayerTouchLayerState extends State<PlayerTouchLayer> {
  _TouchGesture? _g;
  Timer? _holdTimer;
  Timer? _tapTimer;
  ({int at, int zone})? _lastTap;
  final Set<int> _pointers = {};
  String _hint = '';
  Timer? _hintTimer;

  @override
  void dispose() {
    _cancel(sync: false);
    super.dispose();
  }

  void _showHint(String text, Duration hideAfter) {
    _hintTimer?.cancel();
    setState(() => _hint = text);
    if (hideAfter > Duration.zero) {
      _hintTimer = Timer(hideAfter, () {
        if (mounted) setState(() => _hint = '');
      });
    }
  }

  /// Tears down the in-flight gesture. [sync] false during dispose: the
  /// element is already defunct and must not be marked dirty.
  void _cancel({bool sync = true}) {
    _holdTimer?.cancel();
    _tapTimer?.cancel();
    _hintTimer?.cancel();
    final g = _g;
    if (g != null) {
      if (g.rate != null) unawaited(widget.host.setRate(g.rate!));
      // Same as web cancel(): a volume swipe cut short is undone, not left
      // half-applied.
      if (g.axis == TouchAxis.volume)
        unawaited(widget.host.setVolume(g.volume));
    }
    _g = null;
    _lastTap = null;
    _pointers.clear();
    if (sync && mounted && _hint.isNotEmpty) setState(() => _hint = '');
  }

  void _onPointerDown(PointerDownEvent e) {
    if (!widget.enabled) return;
    if (e.kind == PointerDeviceKind.mouse) return;
    _pointers.add(e.pointer);
    if (_pointers.length > 1) {
      _cancel();
      return;
    }
    final box = context.findRenderObject() as RenderBox?;
    final size = box?.size ?? Size.zero;
    _g = _TouchGesture(
      pointer: e.pointer,
      x: e.localPosition.dx,
      y: e.localPosition.dy,
      w: size.width < 1 ? 1 : size.width,
      h: size.height < 1 ? 1 : size.height,
      from: widget.host.positionSeconds(),
      volume: widget.host.volume(),
      controlsWereVisible: widget.host.controlsVisible(),
    );
    widget.host.pokeControls();
    _holdTimer = Timer(holdDelay, () {
      final g = _g;
      if (g == null || g.axis != TouchAxis.none) return;
      if (!widget.host.isPlaying()) return;
      _tapTimer?.cancel();
      _lastTap = null;
      g.axis = TouchAxis.hold;
      final rate = widget.host.currentRate();
      g.rate = rate;
      final next = rate > holdPlaybackRate ? rate : holdPlaybackRate;
      unawaited(widget.host.setRate(next));
      _showHint('${_fmtRate(next)}× 倍速播放中', Duration.zero);
    });
  }

  void _onPointerMove(PointerMoveEvent e) {
    final g = _g;
    if (g == null || g.pointer != e.pointer) return;
    final dx = e.localPosition.dx - g.x;
    final dy = e.localPosition.dy - g.y;
    if (dx.abs() < 12 && dy.abs() < 12) return;
    g.moved = true;
    if (g.axis == TouchAxis.none) {
      _holdTimer?.cancel();
      _tapTimer?.cancel();
      _lastTap = null;
      if (dx.abs() > dy.abs() * 1.2) {
        g.axis = TouchAxis.seek;
      } else if (g.x > g.w / 2 &&
          (widget.host.volumeSwipeEnabled?.call() ?? true)) {
        g.axis = TouchAxis.volume;
      } else {
        g.axis = TouchAxis.scroll;
      }
    }
    switch (g.axis) {
      case TouchAxis.seek:
        final total = widget.host.durationSeconds();
        final target = swipeSeekTarget(g.from, dx, g.w, total);
        if (target == null) {
          g.to = null;
          _showHint('时长未知', Duration.zero);
          return;
        }
        g.to = target;
        final delta = target - g.from;
        _showHint(
          '${delta >= 0 ? '快进' : '快退'} ${gestureClock(delta.abs())} → ${gestureClock(target)}',
          Duration.zero,
        );
      case TouchAxis.volume:
        final vol = swipeVolumeTarget(g.volume, dy, g.h);
        unawaited(widget.host.setVolume(vol));
        _showHint('音量 ${vol.round()}%', Duration.zero);
      case TouchAxis.hold:
      case TouchAxis.scroll:
      case TouchAxis.none:
        break;
    }
  }

  void _onPointerUp(PointerUpEvent e) {
    final g = _g;
    if (g == null || g.pointer != e.pointer) return;
    _pointers.remove(e.pointer);
    _holdTimer?.cancel();
    _g = null;
    if (g.rate != null) unawaited(widget.host.setRate(g.rate!));
    switch (g.axis) {
      case TouchAxis.seek:
        final to = g.to;
        if (to != null) {
          unawaited(widget.host.seekTo(to));
          _showHint(
            '已定位到 ${gestureClock(to)}',
            const Duration(milliseconds: 800),
          );
        } else {
          _showHint('', Duration.zero);
        }
        return;
      case TouchAxis.hold:
      case TouchAxis.volume:
        _showHint(_hint, const Duration(milliseconds: 700));
        return;
      case TouchAxis.scroll:
        _showHint('', Duration.zero);
        return;
      case TouchAxis.none:
        break;
    }
    if (g.moved) return;
    final zone = doubleTapZone(g.x, g.w);
    final last = _lastTap;
    final now = DateTime.now().millisecondsSinceEpoch;
    if (last != null &&
        now - last.at < doubleTapWindow.inMilliseconds &&
        last.zone == zone) {
      _tapTimer?.cancel();
      _lastTap = null;
      if (zone != 0) {
        final total = widget.host.durationSeconds();
        final target = clampSeekTime(
          widget.host.positionSeconds() + zone * doubleTapSeekSeconds,
          total,
        );
        unawaited(widget.host.seekTo(target));
        _showHint(
          '${zone > 0 ? '快进' : '快退'} ${doubleTapSeekSeconds.toInt()} 秒 · ${gestureClock(target)}',
          const Duration(milliseconds: 900),
        );
      } else {
        unawaited(widget.host.togglePlay());
      }
    } else {
      _tapTimer?.cancel();
      _lastTap = (at: now, zone: zone);
      _tapTimer = Timer(doubleTapWindow, () {
        _lastTap = null;
        if (widget.host.isPlaying() && g.controlsWereVisible) {
          widget.host.setControlsVisible(false);
        } else {
          widget.host.pokeControls();
        }
      });
    }
  }

  void _onPointerCancel(PointerCancelEvent e) {
    if (_g?.pointer == e.pointer || _pointers.contains(e.pointer)) _cancel();
  }

  static String _fmtRate(double r) =>
      r == r.roundToDouble() ? r.toInt().toString() : r.toStringAsFixed(1);

  @override
  Widget build(BuildContext context) {
    return Listener(
      behavior: HitTestBehavior.translucent,
      onPointerDown: _onPointerDown,
      onPointerMove: _onPointerMove,
      onPointerUp: _onPointerUp,
      onPointerCancel: _onPointerCancel,
      child: Stack(
        fit: StackFit.expand,
        children: [
          widget.child,
          if (_hint.isNotEmpty)
            Positioned(
              left: 0,
              right: 0,
              top: 24,
              child: IgnorePointer(
                child: Center(
                  child: Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 12,
                      vertical: 6,
                    ),
                    decoration: BoxDecoration(
                      color: const Color(0xCC000000),
                      borderRadius: BorderRadius.circular(8),
                    ),
                    child: Text(
                      _hint,
                      style: const TextStyle(
                        fontSize: 13,
                        color: Color(0xFFFFFFFF),
                      ),
                    ),
                  ),
                ),
              ),
            ),
        ],
      ),
    );
  }
}
