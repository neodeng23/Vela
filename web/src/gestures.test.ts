import { describe, expect, it } from 'vitest'
import { clampSeekTime, doubleTapZone, swipeSeekTarget } from './gestures'

describe('touch gestures', () => {
  it('double tap zones: 35% sides, middle pause', () => {
    expect(doubleTapZone(100, 0, 1000)).toBe(-1)
    expect(doubleTapZone(349, 0, 1000)).toBe(-1)
    expect(doubleTapZone(350, 0, 1000)).toBe(0)
    expect(doubleTapZone(650, 0, 1000)).toBe(0)
    expect(doubleTapZone(651, 0, 1000)).toBe(1)
    expect(doubleTapZone(900, 0, 1000)).toBe(1)
  })

  it('clamps seek target into the media duration', () => {
    expect(clampSeekTime(-5, 100)).toBe(0)
    expect(clampSeekTime(50, 100)).toBe(50)
    expect(clampSeekTime(500, 100)).toBe(99.9)
    expect(clampSeekTime(50, 0)).toBe(50)
  })

  it('swipe seek quantizes to 15s steps based on duration', () => {
    // 2h movie: full-width swipe span = max(150, 7200*0.04=288) = 288s.
    // Half-width = 144s => ceil(144/15)=10 steps => 150s.
    expect(swipeSeekTarget(100, 500, 1000, 7200)).toBe(250)
    expect(swipeSeekTarget(1000, -500, 1000, 7200)).toBe(850)
    // Short video: span clamped to duration / min 150 => 150*0.1 = 15 => 1 step.
    expect(swipeSeekTarget(10, 100, 1000, 60)).toBe(25)
    expect(swipeSeekTarget(10, 0, 1000, 0)).toBeNull()
  })
})
