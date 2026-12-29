import { describe, expect, it } from 'vitest'
import { nextSyncedHref } from './urlSync'

describe('nextSyncedHref', () => {
  it('updates and deletes query params while preserving unrelated params and hash', () => {
    const href = nextSyncedHref(
      { pathname: '/folders', search: '?library=9&pages=3&category=%E5%9B%BD%E4%BA%A7', hash: '#top' },
      { pages: null, category: '', sort: 'rating' },
    )
    expect(href).toBe('/folders?library=9&sort=rating#top')
  })

  it('fresh=true drops all existing query params', () => {
    const href = nextSyncedHref(
      { pathname: '/search', search: '?q=old&tag_ids=1,2', hash: '' },
      { q: 'new' },
      { expectedPath: '/search', fresh: true },
    )
    expect(href).toBe('/search?q=new')
  })

  it('accepts trailing-slash pathname for expectedPath guard', () => {
    const href = nextSyncedHref(
      { pathname: '/folders/', search: '?library=1', hash: '' },
      { pages: '2' },
      { expectedPath: '/folders' },
    )
    expect(href).toBe('/folders/?library=1&pages=2')
  })

  it('returns null when route is navigating away (pathname differs) or URL already equal', () => {
    expect(
      nextSyncedHref(
        { pathname: '/work/123', search: '', hash: '' },
        { tab: 'tags' },
        { expectedPath: '/admin' },
      ),
    ).toBeNull()
    expect(
      nextSyncedHref(
        { pathname: '/admin', search: '?tab=logs', hash: '' },
        { tab: 'logs' },
        { expectedPath: '/admin' },
      ),
    ).toBeNull()
  })
})
