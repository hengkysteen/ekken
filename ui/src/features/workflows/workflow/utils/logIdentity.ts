import type { LogEntry } from '../api'

export function getLogEntryId(entry: LogEntry): string | undefined {
  return entry.seq ? `${entry.run_id}:${entry.seq}` : undefined
}

export function createLogEntryKey() {
  // Legacy entries have no persisted identity. A new object or a moved row gets a fresh key.
  const legacyIds = new WeakMap<LogEntry, number>()
  let nextLegacyId = 0

  return (entry: LogEntry, index: number) => {
    const id = getLogEntryId(entry)
    if (id) return id

    let legacyId = legacyIds.get(entry)
    if (legacyId === undefined) {
      legacyId = ++nextLegacyId
      legacyIds.set(entry, legacyId)
    }
    return `legacy:${legacyId}:${index}`
  }
}
