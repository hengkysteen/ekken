import { describe, expect, it } from 'vitest'
import { appendTag, formatRef, normalizeTags, sanitizeTagInput } from './credentials'

describe('formatRef', () => {
  it('shows a placeholder for an empty reference and wraps a credential key', () => {
    expect(formatRef('')).toBe('{{ cred.KEY_NAME }}')
    expect(formatRef('cred.')).toBe('{{ cred.KEY_NAME }}')
    expect(formatRef('cred.MY_API_KEY')).toBe('{{ cred.MY_API_KEY }}')
  })
})

describe('normalizeTags', () => {
  it('keeps string tags in their original order and drops invalid entries', () => {
    expect(normalizeTags(['Team', false, '', 8, '   ', 'API', 'Team'])).toEqual(['Team', 'API', 'Team'])
    expect(normalizeTags('["Team", null, {}, "API"]')).toEqual(['Team', 'API'])
  })

  it('reads legacy comma-separated tags and preserves single tags', () => {
    expect(normalizeTags('Team, , API,')).toEqual(['Team', 'API'])
    expect(normalizeTags('TEAM_A')).toEqual(['TEAM_A'])
    expect(normalizeTags('123')).toEqual(['123'])
  })

  it('returns an empty list for missing or unsupported values', () => {
    for (const value of [undefined, null, '', ' ', 123, { tag: 'API' }]) {
      expect(normalizeTags(value)).toEqual([])
    }
  })
})

describe('credential tag input', () => {
  it('applies the existing uppercase and underscore rules before appending', () => {
    expect(sanitizeTagInput('Team - Key!')).toBe('TEAM__KEY')
    const tags = ['API']
    expect(appendTag(tags, ' service key ')).toEqual(['API', 'SERVICE_KEY'])
    expect(tags).toEqual(['API'])
    expect(appendTag(tags, ' api ')).toBe(tags)
    expect(appendTag(tags, ' ! ')).toBe(tags)
  })
})
