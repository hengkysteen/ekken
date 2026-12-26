export interface ApiResponse<T> {
  ok: boolean
  data: T
  error?: string
  code?: string
}

export class ApiError extends Error {
  constructor(message: string, readonly status: number, readonly code?: string, options?: ErrorOptions) {
    super(message, options)
    this.name = 'ApiError'
  }
}

const BASE = '/api'

export async function request<T>(url: string, options: RequestInit = {}): Promise<T> {
  const headers = new Headers(options.headers)
  if (!headers.has('Content-Type')) headers.set('Content-Type', 'application/json')
  const res = await fetch(`${BASE}${url}`, { ...options, headers })

  const statusMessage = `Server error: ${res.status} ${res.statusText}`.trimEnd()
  const contentType = res.headers.get('content-type')?.split(';')[0]?.trim().toLowerCase()
  if (contentType !== 'application/json' && !contentType?.endsWith('+json')) {
    const message = res.ok ? 'Expected a JSON response from server' : statusMessage
    throw new ApiError(message, res.status)
  }

  let data: ApiResponse<T> | null
  try {
    data = await res.json()
  } catch (cause) {
    // Preserve aborts and transport errors while reading the response body.
    if (!(cause instanceof SyntaxError)) throw cause
    const message = res.ok ? 'Invalid JSON response from server' : statusMessage
    throw new ApiError(message, res.status, undefined, { cause })
  }

  if (!res.ok || data?.ok !== true) {
    const fallback = res.ok ? 'Request failed' : statusMessage
    const message = typeof data?.error === 'string' && data.error.trim() ? data.error : fallback
    const code = typeof data?.code === 'string' ? data.code : undefined
    throw new ApiError(message, res.status, code)
  }
  return data.data
}

type JsonRequestOptions = Omit<RequestInit, 'body' | 'method'>

export function postJson<T>(url: string, body: unknown, options?: JsonRequestOptions): Promise<T> {
  return request<T>(url, { ...options, method: 'POST', body: JSON.stringify(body) })
}

export function putJson<T>(url: string, body: unknown, options?: JsonRequestOptions): Promise<T> {
  return request<T>(url, { ...options, method: 'PUT', body: JSON.stringify(body) })
}

export function del<T>(url: string, options?: Omit<RequestInit, 'method'>): Promise<T> {
  return request<T>(url, { ...options, method: 'DELETE' })
}
