export const RESUME_MIN_POSITION_SECONDS = 10
export const RESUME_MIN_REMAINING_SECONDS = 30
export const RESUME_PROMPT_TIMEOUT_MS = 8000

/**
 * Mirrors SakuraMedia playback_resume_policy.dart: a stored position is worth
 * offering only after the first 10s and when more than 30s remain.
 */
export function resolvePlaybackResumePosition(
  storedPositionSeconds: number,
  durationSeconds: number,
): number | null {
  if (!Number.isFinite(storedPositionSeconds) || storedPositionSeconds <= RESUME_MIN_POSITION_SECONDS) {
    return null
  }
  if (durationSeconds > 0 && durationSeconds - storedPositionSeconds <= RESUME_MIN_REMAINING_SECONDS) {
    return null
  }
  return Math.floor(storedPositionSeconds)
}
