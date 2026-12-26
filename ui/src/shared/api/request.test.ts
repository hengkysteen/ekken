import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, del, postJson, putJson, request } from './request'

const fetchMock = vi.fn<typeof fetch>()

beforeEach(() => {
  fetchMock.mockReset()
  vi.stubGlobal('fetch', fetchMock)
})

afterEach(() => vi.unstubAllGlobals())

describe('request', () => {
  it('returns the envelope data and merges Headers without overwriting caller values', async () => {
    fetchMock.mockResolvedValueOnce(Response.json({ ok: true, data: 0 }))
    const headers = new Headers({ 'X-Test': 'present', 'Content-Type': 'application/custom+json' })
    const signal = new AbortController().signal

    await expect(request<number>('/sample', { headers, signal })).resolves.toBe(0)

    expect(fetchMock).toHaveBeenCalledWith('/api/sample', expect.objectContaining({ signal }))
    const sentHeaders = new Headers(fetchMock.mock.calls[0][1]?.headers)
    expect(sentHeaders.get('X-Test')).toBe('present')
    expect(sentHeaders.get('Content-Type')).toBe('application/custom+json')
  })

  it('retains the HTTP status, message and optional code from a JSON error', async () => {
    fetchMock.mockResolvedValueOnce(Response.json({
      ok: false,
      error: 'Workflow has validation errors',
      code: 'INVALID_WORKFLOW',
    }, { status: 422, headers: { 'Content-Type': 'application/problem+json' } }))

    await expect(request('/sample')).rejects.toMatchObject({
      name: 'ApiError',
      status: 422,
      message: 'Workflow has validation errors',
      code: 'INVALID_WORKFLOW',
    })
  })

  it('rejects both HTTP errors and failed envelopes', async () => {
    fetchMock
      .mockResolvedValueOnce(Response.json({ ok: true, data: 1 }, { status: 500 }))
      .mockResolvedValueOnce(Response.json({ ok: false, error: 'Request was rejected' }))

    await expect(request('/sample')).rejects.toMatchObject({ status: 500 })
    await expect(request('/sample')).rejects.toMatchObject({ status: 200, message: 'Request was rejected' })
  })

  it('reports unexpected content and malformed JSON as API errors', async () => {
    fetchMock
      .mockResolvedValueOnce(new Response('Unavailable', { status: 503, headers: { 'Content-Type': 'text/plain' } }))
      .mockResolvedValueOnce(new Response('{', { headers: { 'Content-Type': 'application/json; charset=utf-8' } }))

    await expect(request('/sample')).rejects.toBeInstanceOf(ApiError)
    await expect(request('/sample')).rejects.toMatchObject({
      status: 200,
      message: 'Invalid JSON response from server',
    })
  })

  it('propagates request aborts as they are', async () => {
    const abort = new DOMException('Request interrupted', 'AbortError')
    fetchMock.mockRejectedValueOnce(abort)
    await expect(request('/sample')).rejects.toBe(abort)
  })

  it('serializes JSON bodies and preserves void envelopes for deletes', async () => {
    fetchMock
      .mockResolvedValueOnce(Response.json({ ok: true, data: 'created' }))
      .mockResolvedValueOnce(Response.json({ ok: true, data: 'updated' }))
      .mockResolvedValueOnce(Response.json({ ok: true }))

    await expect(postJson<string>('/sample', { value: false })).resolves.toBe('created')
    await expect(putJson<string>('/sample/id', { value: 0 })).resolves.toBe('updated')
    await expect(del<void>('/sample/id')).resolves.toBeUndefined()

    expect(fetchMock.mock.calls.map(([url, init]) => [url, init?.method, init?.body])).toEqual([
      ['/api/sample', 'POST', '{"value":false}'],
      ['/api/sample/id', 'PUT', '{"value":0}'],
      ['/api/sample/id', 'DELETE', undefined],
    ])
    expect(new Headers(fetchMock.mock.calls[0][1]?.headers).get('Content-Type')).toBe('application/json')
  })
})
