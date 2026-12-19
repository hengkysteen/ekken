import { describe, it, expect } from 'vitest'
import { resolveEntryMedia, parseCsvRows } from './logMedia'

describe('logMedia helpers', () => {
  it('prefers backend LogMedia when present', () => {
    const media = resolveEntryMedia({
      time: '2026-12-18T00:00:00Z',
      level: 'debug',
      message: 'saved screenshot',
      raw: 'BASE64',
      media: {
        kind: 'image',
        mime: 'image/png',
        url: '/api/workflows/wf1/media/abc.png',
        name: 'abc.png',
      },
    })
    expect(media).toEqual({
      kind: 'image',
      mime: 'image/png',
      url: '/api/workflows/wf1/media/abc.png',
      name: 'abc.png',
    })
  })

  it('falls back to inline image_base64 inside JSON raw logs', () => {
    const media = resolveEntryMedia({
      time: '2026-12-18T00:00:00Z',
      level: 'debug',
      message: 'saved image',
      raw: JSON.stringify({ mime_type: 'image/jpeg', image_base64: '/9j/4AAQ' }),
    })
    expect(media).toEqual({
      kind: 'image',
      mime: 'image/jpeg',
      url: 'data:image/jpeg;base64,/9j/4AAQ',
    })
  })

  it('returns null for plain JSON without media', () => {
    const media = resolveEntryMedia({
      time: '2026-12-18T00:00:00Z',
      level: 'debug',
      message: 'plain',
      raw: JSON.stringify({ status: 'ok', count: 3 }),
    })
    expect(media).toBeNull()
  })

  it('parses quoted CSV rows accurately', () => {
    const rows = parseCsvRows('name,note\n"Alice","Hello, ""World"""\nBob,Simple')
    expect(rows).toEqual([
      ['name', 'note'],
      ['Alice', 'Hello, "World"'],
      ['Bob', 'Simple'],
    ])
  })
})
