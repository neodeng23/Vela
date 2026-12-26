/* Touch gesture math for the web player (mirrors Peach touch-controls.ts).
 * Kept pure so the rules are testable without a DOM. */

export const DOUBLE_TAP_ZONE = 0.35
export const DOUBLE_TAP_SEEK_SECONDS = 10
export const SWIPE_SEEK_STEP_SECONDS = 15
export const HOLD_PLAYBACK_RATE = 2
export const HOLD_DELAY_MS = 500
export const DOUBLE_TAP_MS = 300

/** Clamp a seek target into [0, duration - 0.1] when duration is known. */
export function clampSeekTime(time: number, duration: number): number {
  if (!Number.isFinite(duration) || duration <= 0) return Math.max(0, time)
  return Math.min(Math.max(0, time), Math.max(0, duration - 0.1))
}

/** -1 = left seek zone, 0 = middle play/pause zone, 1 = right seek zone. */
export function doubleTapZone(clientX: number, left: number, width: number): -1 | 0 | 1 {
  if (!Number.isFinite(width) || width <= 0) return 0
  const pos = (clientX - left) / width
  if (pos < DOUBLE_TAP_ZONE) return -1
  if (pos > 1 - DOUBLE_TAP_ZONE) return 1
  return 0
}

/** Peach swipe rule: a full-screen swipe covers ~4% of duration (min 150s),
 * quantized to `step` seconds. Returns the target time, or null when the
 * duration is unknown. */
export function swipeSeekTarget(
  from: number,
  dx: number,
  width: number,
  duration: number,
  step = SWIPE_SEEK_STEP_SECONDS,
): number | null {
  if (!Number.isFinite(duration) || duration <= 0) return null
  const span = Math.min(duration, Math.max(150, duration * 0.04))
  const distance = Math.min(Math.abs(dx) / Math.max(width, 1), 1)
  const steps = Math.max(1, Math.ceil((span * distance) / step))
  return clampSeekTime(from + Math.sign(dx) * steps * step, duration)
}
