export function getErrorMessage(error: unknown, fallback = 'Unknown error'): string {
  const message = typeof error === 'object' && error !== null && 'message' in error
    ? error.message
    : error
  return typeof message === 'string' && message.trim() ? message : fallback
}
