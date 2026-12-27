/// Mirrors web/src/resume.ts (SakuraMedia playback_resume_policy.dart):
/// only offer to resume after 10s and while more than 30s remain.
const int resumeMinPositionSeconds = 10;
const int resumeMinRemainingSeconds = 30;
const int resumePromptTimeoutMs = 8000;

int? resolvePlaybackResumePosition(
  int storedPositionSeconds,
  int durationSeconds,
) {
  if (storedPositionSeconds <= resumeMinPositionSeconds) return null;
  if (durationSeconds > 0 &&
      durationSeconds - storedPositionSeconds <= resumeMinRemainingSeconds) {
    return null;
  }
  return storedPositionSeconds;
}
