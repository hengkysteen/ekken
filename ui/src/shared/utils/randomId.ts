export interface AutoGenerateIDConfig {
  prefix?: string
  bytes?: number
}

export function generateRandomID(config?: boolean | AutoGenerateIDConfig): string {
  const bytesCount =
    typeof config === 'object' && config !== null && typeof config.bytes === 'number' && config.bytes > 0
      ? config.bytes
      : 8
  const prefix =
    typeof config === 'object' && config !== null && typeof config.prefix === 'string'
      ? config.prefix
      : ''

  const bytes = new Uint8Array(bytesCount)
  let token = ''
  if (typeof window !== 'undefined' && window.crypto?.getRandomValues) {
    window.crypto.getRandomValues(bytes)
    token = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
  } else {
    token = `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 10)}`
  }
  return `${prefix}${token}`
}
