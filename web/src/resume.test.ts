import { describe, expect, it } from 'vitest'
import { resolvePlaybackResumePosition } from './resume'

describe('resolvePlaybackResumePosition', () => {
  it('ignores positions in the first 10 seconds or near the end', () => {
    expect(resolvePlaybackResumePosition(0, 3600)).toBeNull()
    expect(resolvePlaybackResumePosition(10, 3600)).toBeNull()
    expect(resolvePlaybackResumePosition(3570, 3600)).toBeNull()
    expect(resolvePlaybackResumePosition(3571, 3600)).toBeNull()
  })

  it('returns useful stored positions', () => {
    expect(resolvePlaybackResumePosition(11, 3600)).toBe(11)
    expect(resolvePlaybackResumePosition(1204.9, 3600)).toBe(1204)
    expect(resolvePlaybackResumePosition(120, 0)).toBe(120)
  })
})
