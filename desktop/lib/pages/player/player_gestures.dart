/* Touch gesture math for the Android player (mirrors web/src/gestures.ts,
 * which mirrors Peach touch-controls.ts). Kept pure so the rules are testable
 * without a widget tree. */
const double doubleTapZoneRatio = 0.35;
const double doubleTapSeekSeconds = 10;
const double swipeSeekStepSeconds = 15;
const double holdPlaybackRate = 2.0;
const holdDelay = Duration(milliseconds: 500);
const doubleTapWindow = Duration(milliseconds: 300);

/// Clamp a seek target into [0, duration - 0.1] when duration is known.
double clampSeekTime(double time, double duration) {
  if (!duration.isFinite || duration <= 0) return time < 0 ? 0 : time;
  final max = duration - 0.1;
  if (max < 0) return 0;
  return time.clamp(0.0, max).toDouble();
}

/// -1 = left seek zone, 0 = middle play/pause zone, 1 = right seek zone.
int doubleTapZone(double localX, double width) {
  if (!width.isFinite || width <= 0) return 0;
  final pos = localX / width;
  if (pos < doubleTapZoneRatio) return -1;
  if (pos > 1 - doubleTapZoneRatio) return 1;
  return 0;
}

/// Peach swipe rule: a full-screen swipe covers ~4% of duration (min 150s),
/// quantized to [step] seconds. Returns the target time, or null when the
/// duration is unknown.
double? swipeSeekTarget(
  double from,
  double dx,
  double width,
  double duration, {
  double step = swipeSeekStepSeconds,
}) {
  if (!duration.isFinite || duration <= 0) return null;
  final span = duration < 150.0
      ? duration
      : (duration * 0.04 > 150.0 ? duration * 0.04 : 150.0);
  final distance = (dx.abs() / (width < 1 ? 1 : width)).clamp(0.0, 1.0);
  final steps = ((span * distance) / step).ceil();
  final n = steps < 1 ? 1 : steps;
  // Mirrors web Math.sign(dx): a zero dx leaves `from` untouched.
  if (dx == 0) return clampSeekTime(from, duration);
  final signed = dx > 0 ? n : -n;
  return clampSeekTime(from + signed * step, duration);
}

/// Vertical swipe: full height = full volume range. [from] 0..100.
double swipeVolumeTarget(double from, double dy, double height) {
  final h = height < 1 ? 1 : height;
  return (from - dy / h * 100).clamp(0.0, 100.0).toDouble();
}

/// Gesture axis once movement exceeds the slop.
enum TouchAxis { none, seek, volume, hold, scroll }

/// Clock text for the HUD (m:ss or h:mm:ss).
String gestureClock(double seconds) {
  if (!seconds.isFinite || seconds < 0) seconds = 0;
  final s = seconds.round();
  final h = s ~/ 3600;
  final m = (s % 3600) ~/ 60;
  final sec = s % 60;
  String two(int v) => v.toString().padLeft(2, '0');
  return h > 0 ? '$h:${two(m)}:${two(sec)}' : '${two(m)}:${two(sec)}';
}
