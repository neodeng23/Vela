import { describe, expect, it } from 'vitest'
import { canReplaceDuplicate, defaultKeepId, type DuplicateFileLike } from './duplicates'

describe('defaultKeepId', () => {
  it('picks the file added most recently', () => {
    expect(
      defaultKeepId([
        { id: 10, created_at: '2026-12-24T08:23:39Z' },
        { id: 20, created_at: '2026-12-30T16:17:31Z' },
      ]),
    ).toBe(20)
    expect(
      defaultKeepId([
        { id: 20, created_at: '2026-12-30T16:17:31Z' },
        { id: 10, created_at: '2026-12-24T08:23:39Z' },
      ]),
    ).toBe(20)
  })
  it('breaks created_at ties by id and tolerates missing created_at', () => {
    expect(defaultKeepId([{ id: 3, created_at: 'x' }, { id: 4, created_at: 'x' }])).toBe(4)
    expect(defaultKeepId([{ id: 3 }, { id: 4 }])).toBe(4)
    expect(defaultKeepId([])).toBe(0)
  })
})

describe('canReplaceDuplicate', () => {
  const pair = (a: DuplicateFileLike, b: DuplicateFileLike) => [a, b]
  it('allows a two-file same-film group from the same source with one extension', () => {
    expect(
      canReplaceDuplicate(
        pair(
          { id: 1, library_source: '115', file_name: 'JUY-300.mp4' },
          { id: 2, library_source: '115', file_name: 'JUY-300-LTX.mp4' },
        ),
        true,
      ),
    ).toBe(true)
  })
  it('rejects bigger groups, non same-film lists, mixed sources and mixed extensions', () => {
    expect(
      canReplaceDuplicate(
        [
          { id: 1, library_source: '115', file_name: 'a.mp4' },
          { id: 2, library_source: '115', file_name: 'b.mp4' },
          { id: 3, library_source: '115', file_name: 'c.mp4' },
        ],
        true,
      ),
    ).toBe(false)
    expect(
      canReplaceDuplicate(
        pair({ id: 1, library_source: '115', file_name: 'a.mp4' }, { id: 2, library_source: '115', file_name: 'b.mp4' }),
        false,
      ),
    ).toBe(false)
    expect(
      canReplaceDuplicate(
        pair({ id: 1, library_source: '115', file_name: 'a.mp4' }, { id: 2, library_source: 'local', file_name: 'b.mp4' }),
        true,
      ),
    ).toBe(false)
    expect(
      canReplaceDuplicate(
        pair({ id: 1, library_source: '115', file_name: 'a.mp4' }, { id: 2, library_source: '115', file_name: 'b.mkv' }),
        true,
      ),
    ).toBe(false)
  })
})
