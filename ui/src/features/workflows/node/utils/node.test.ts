import { describe, expect, it } from 'vitest'
import type { NodeActionDefinition } from '../types/node'
import { serializeActionForSave } from './node'

describe('serializeActionForSave', () => {
  it('keeps runtime values and strips catalog metadata from actions and fields', () => {
    const action: NodeActionDefinition = {
      type: 'send',
      label: 'Send data',
      description: 'Send a request',
      has_response: true,
      response_var: 'send_result',
      auto_layout: [[{ key: 'enabled', flex: 24 }]],
      fields: [
        { key: 'enabled', label: 'Enabled', type: 'boolean', required: true, default: true, value: false },
        { key: 'attempts', label: 'Attempts', type: 'number', value: 0 },
        { key: 'payload', label: 'Payload', type: 'json', value: { nested: ['', null, { ok: true }] } },
        { key: 'optional', label: 'Optional value', type: 'string' },
        { key: '', label: 'Unkeyed field', type: 'string', value: 'ignored' },
      ],
    }

    const payload = serializeActionForSave(action)
    expect(payload).toStrictEqual({
      type: 'send',
      response_var: 'send_result',
      fields: [
        { key: 'enabled', value: false },
        { key: 'attempts', value: 0 },
        { key: 'payload', value: { nested: ['', null, { ok: true }] } },
        { key: 'optional', value: undefined },
      ],
    })
    expect(JSON.parse(JSON.stringify(payload)).fields[3]).toEqual({ key: 'optional' })
    expect(action.fields[0]).toMatchObject({ label: 'Enabled', default: true })
  })

  it('normalizes absent actions and omits an empty response variable', () => {
    expect(serializeActionForSave(undefined)).toEqual({ type: '', fields: [] })
    expect(serializeActionForSave(null)).toEqual({ type: '', fields: [] })
    expect(serializeActionForSave({ type: 'send', fields: [], response_var: '' }))
      .toStrictEqual({ type: 'send', fields: [] })
  })
})
