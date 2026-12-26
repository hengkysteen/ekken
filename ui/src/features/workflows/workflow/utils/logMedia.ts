import type { LogEntry, LogMedia } from '@workflows/workflow/api'

/**
 * Resolves renderable media for a log entry.
 * Prefers backend-captured `entry.media`, with a client-side fallback for legacy
 * logs that contain inline `image_base64` / `data_url` payloads in `entry.raw`.
 */
export function resolveEntryMedia(entry: LogEntry): LogMedia | null {
  if (entry.media && entry.media.url && entry.media.kind) {
    return entry.media
  }

  const raw = entry.raw?.trim()
  if (!raw || raw === 'BASE64') {
    return null
  }

  if (/^data:image\/[a-z0-9.+-]+;base64,/i.test(raw)) {
    const mimeMatch = raw.match(/^data:([^;]+);base64,/i)
    return {
      kind: 'image',
      mime: mimeMatch?.[1] || 'image/png',
      url: raw,
    }
  }

  if (raw.startsWith('{')) {
    try {
      const parsed = JSON.parse(raw)
      if (parsed && typeof parsed === 'object') {
        const mime =
          typeof parsed.mime_type === 'string' && parsed.mime_type.trim()
            ? parsed.mime_type.trim()
            : typeof parsed.mime === 'string' && parsed.mime.trim()
              ? parsed.mime.trim()
              : 'image/png'

        const b64Candidate =
          typeof parsed.image_base64 === 'string' && parsed.image_base64.trim()
            ? parsed.image_base64.trim()
            : typeof parsed.screenshot_base64 === 'string' && parsed.screenshot_base64.trim()
              ? parsed.screenshot_base64.trim()
              : typeof parsed.data_url === 'string' && parsed.data_url.trim()
                ? parsed.data_url.trim()
                : ''

        if (b64Candidate) {
          const url = b64Candidate.startsWith('data:')
            ? b64Candidate
            : `data:${mime};base64,${b64Candidate}`
          return {
            kind: 'image',
            mime,
            url,
          }
        }
      }
    } catch {
      return null
    }
  }

  return null
}

/**
 * Lightweight RFC 4180-compatible CSV parser for log table previews.
 */
export function parseCsvRows(text: string, maxRows = 200): string[][] {
  const rows: string[][] = []
  let row: string[] = []
  let cell = ''
  let inQuotes = false

  for (let i = 0; i < text.length; i++) {
    const ch = text[i]
    if (inQuotes) {
      if (ch === '"') {
        if (text[i + 1] === '"') {
          cell += '"'
          i++
        } else {
          inQuotes = false
        }
      } else {
        cell += ch
      }
      continue
    }

    if (ch === '"') {
      inQuotes = true
    } else if (ch === ',') {
      row.push(cell)
      cell = ''
    } else if (ch === '\r') {
      if (text[i + 1] === '\n') i++
      row.push(cell)
      rows.push(row)
      row = []
      cell = ''
      if (rows.length >= maxRows) return rows
    } else if (ch === '\n') {
      row.push(cell)
      rows.push(row)
      row = []
      cell = ''
      if (rows.length >= maxRows) return rows
    } else {
      cell += ch
    }
  }

  if (cell.length > 0 || row.length > 0) {
    row.push(cell)
    rows.push(row)
  }

  return rows
}

export function formatTime(timeStr: string) {
  try {
    const date = new Date(timeStr)
    return date.toLocaleTimeString('en-GB', {
      hour12: false,
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      fractionalSecondDigits: 3
    })
  } catch (e) {
    return timeStr
  }
}

export function formatRaw(raw: string | undefined) {
  if (!raw) return ''
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch (e) {
    return raw
  }
}
