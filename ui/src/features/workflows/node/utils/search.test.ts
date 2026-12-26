import { describe, expect, it } from 'vitest'
import type { NodeDefinition } from '../types/node'
import { groupNodesByTags } from './groupNodesByTags'
import { matchesMyNodeSearch, matchesSearch } from './search'

const trigger: NodeDefinition = {
  type: 'webhook',
  label: 'HTTP Trigger',
  description: '',
  tags: ['Trigger', 'Network', 'Trigger'],
  actions: [{ type: 'listen', label: 'Receive event', description: '', fields: [], has_response: false }],
  output_handles: ['success'],
}
const untagged: NodeDefinition = { ...trigger, type: 'task', tags: undefined }

describe('groupNodesByTags', () => {
  it('deduplicates tags, groups untagged nodes under Other and preserves catalog order', () => {
    const second = { ...trigger, type: 'timer' }
    expect(groupNodesByTags([trigger, second, untagged])).toEqual([
      { name: 'Trigger', nodes: [trigger, second] },
      { name: 'Network', nodes: [trigger, second] },
      { name: 'Other', nodes: [untagged] },
    ])
  })

  it('shows just the selected group and keeps Other as a fallback only without a filter', () => {
    expect(groupNodesByTags([trigger, untagged], 'Network')).toEqual([{ name: 'Network', nodes: [trigger] }])
    expect(groupNodesByTags([trigger, untagged], 'Other')).toEqual([])
  })
})

describe('node search', () => {
  it('matches a catalog node through its name, type, tags or action metadata', () => {
    for (const term of ['', 'HTTP', 'WEBHOOK', 'network', 'listen', 'receive']) {
      expect(matchesSearch(trigger, term)).toBe(true)
    }
    expect(matchesSearch(trigger, 'no match')).toBe(false)
  })

  it('matches saved nodes, including their action type and an absent action', () => {
    const item = { id: '1', name: 'Webhook team', type: 'task', label: 'Saved node', tags: ['Ops'], created_at: '' }
    expect(matchesMyNodeSearch(item, 'TEAM')).toBe(true)
    expect(matchesMyNodeSearch(item, 'ops')).toBe(true)
    expect(matchesMyNodeSearch(item, 'listen')).toBe(false)
    expect(matchesMyNodeSearch({ ...item, action: { type: 'listen', fields: [] } }, 'LISTEN')).toBe(true)
  })
})
