import { describe, expect, it } from 'vitest'
import type { NodeDefinition } from '../types/node'
import { validateNodeConfig } from './validation'

const schema: NodeDefinition = {
  type: 'sample',
  label: 'Sample',
  description: '',
  output_handles: ['success'],
  global_fields: [{ key: 'enabled', label: 'Enabled', type: 'boolean', required: true }],
  actions: [{
    type: 'run',
    label: 'Run',
    description: '',
    has_response: false,
    fields: [
      { key: 'limit', label: 'Limit', type: 'number', required: true, default: 10 },
      { key: 'mode', label: 'Mode', type: 'string', options: ['safe', { value: 'fast', label: 'Fast' }] },
      { key: 'payload', label: 'Payload', type: 'json' },
    ],
  }],
}

describe('validateNodeConfig', () => {
  it('accepts false, zero and a value from a labeled option', () => {
    expect(validateNodeConfig({
      type: 'run',
      fields: [
        { key: 'enabled', value: false },
        { key: 'limit', value: 0 },
        { key: 'mode', value: 'fast' },
        { key: 'payload', value: { enabled: false } },
      ],
    }, schema)).toEqual({ valid: true, errors: [] })
  })

  it('accepts an omitted required field when its schema supplies a default', () => {
    expect(validateNodeConfig({
      type: 'run',
      fields: [{ key: 'enabled', value: true }],
    }, schema)).toEqual({ valid: true, errors: [] })
  })

  it('reports unknown fields and missing required fields', () => {
    expect(validateNodeConfig({
      type: 'run',
      fields: [{ key: 'undeclared', value: true }],
    }, schema)).toEqual({
      valid: false,
      errors: ['Unknown field: undeclared', 'Missing required field: Enabled'],
    })
  })

  it('reports wrong types and values outside the option list', () => {
    expect(validateNodeConfig({
      type: 'run',
      fields: [
        { key: 'enabled', value: 'false' },
        { key: 'mode', value: 'unsupported' },
        { key: 'payload', value: [1] },
      ],
    }, schema)).toEqual({
      valid: false,
      errors: [
        'Invalid type for "Enabled": expected boolean, got string',
        'Invalid value for "Mode": must be one of [safe, fast], got "unsupported"',
        'Invalid type for "Payload": expected json, got array',
      ],
    })
  })

  it('reports a missing action schema', () => {
    expect(validateNodeConfig({ type: 'run', fields: [] }, { ...schema, actions: [] }))
      .toEqual({ valid: false, errors: ['Invalid action: run'] })
  })
})
