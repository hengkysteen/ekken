import { expect, it } from 'vitest'
import { createLogEntryKey, getLogEntryId } from './logIdentity'

const entry = { message: 'Same message', time: '', level: 'info' }

it('keeps sequenced log identities across position and instance changes', () => {
  const key = createLogEntryKey()
  const sequenced = { ...entry, run_id: 'run-a', seq: 10 }

  expect(key(sequenced, 3)).toBe('run-a:10')
  expect(key({ ...sequenced }, 0)).toBe(key(sequenced, 3))
  expect(key({ ...sequenced, run_id: 'run-b' }, 0)).not.toBe(key(sequenced, 3))
})

it('invalidates state when a legacy log is replaced or moves', () => {
  const key = createLogEntryKey()
  const original = key(entry, 2)

  expect(getLogEntryId(entry)).toBeUndefined()
  expect(key(entry, 2)).toBe(original)
  expect(key({ ...entry }, 2)).not.toBe(original)
  expect(key(entry, 3)).not.toBe(original)
})
