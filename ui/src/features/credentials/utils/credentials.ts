export function formatRef(key: string): string {
  return `{{ ${!key || key === 'cred.' ? 'cred.KEY_NAME' : key} }}`
}

function isNonemptyTag(tag: unknown): tag is string {
  return typeof tag === 'string' && tag.trim().length > 0
}

export function normalizeTags(tags: unknown): string[] {
  if (Array.isArray(tags)) return tags.filter(isNonemptyTag)
  if (!isNonemptyTag(tags)) return []

  try {
    const parsed: unknown = JSON.parse(tags)
    return Array.isArray(parsed) ? parsed.filter(isNonemptyTag) : [tags]
  } catch {
    return tags.split(',').map(tag => tag.trim()).filter(Boolean)
  }
}

export function sanitizeTagInput(value: string): string {
  return value.toUpperCase().replace(/\s+/g, '_').replace(/[^A-Z0-9_]/g, '')
}

export function appendTag(tags: string[], draft: string): string[] {
  const tag = sanitizeTagInput(draft.trim())
  return tag && !tags.includes(tag) ? [...tags, tag] : tags
}
