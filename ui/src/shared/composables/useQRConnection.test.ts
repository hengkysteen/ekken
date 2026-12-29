import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useQRConnection } from './useQRConnection'

const fetchMock = vi.fn<typeof fetch>()
const options = {
  startUrl: '/api/telegram/start',
  qrUrl: '/api/telegram/qr',
  statusPollUrl: '/api/telegram/status',
  passwordUrl: '/api/telegram/password',
  pollIntervalMs: 100,
}

beforeEach(() => {
  vi.useFakeTimers()
  fetchMock.mockReset()
  vi.stubGlobal('fetch', fetchMock)
})

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('QR connection', () => {
  it('rotates QR images and submits a password for the same session', async () => {
    fetchMock
      .mockResolvedValueOnce(new Response(null, { status: 202 }))
      .mockResolvedValueOnce(Response.json({ status: 'Pairing', qr_version: 1 }))
      .mockResolvedValueOnce(Response.json({ status: 'Pairing', qr_version: 2 }))
      .mockResolvedValueOnce(Response.json({ status: 'PasswordRequired' }))
      .mockResolvedValueOnce(new Response(null, { status: 202 }))
      .mockResolvedValueOnce(Response.json({ status: 'Connected' }))
    const onCancel = vi.fn(async () => {})
    const connection = useQRConnection({ ...options, onCancel })

    await connection.startPairing()
    const id = connection.sessionID.value
    expect(connection.qrImage.value).toBe(`/api/telegram/qr?session=${id}&v=1`)
    await vi.advanceTimersByTimeAsync(100)
    expect(connection.qrImage.value).toBe(`/api/telegram/qr?session=${id}&v=2`)
    await vi.advanceTimersByTimeAsync(100)
    expect(connection.status.value).toBe('PasswordRequired')
    expect(connection.qrImage.value).toBe('')
    await connection.submitPassword('test-password')
    expect(fetchMock.mock.calls[4][1]?.body).toBe(JSON.stringify({ session_id: id, password: 'test-password' }))
    await vi.advanceTimersByTimeAsync(100)
    expect(connection.isConnected.value).toBe(true)

    await connection.cancelPairing(true)
    expect(onCancel).not.toHaveBeenCalled()
    expect(connection.sessionID.value).toBe('')
  })

  it('waits for the session to start before cancelling and ignores stale responses', async () => {
    const start = Promise.withResolvers<Response>()
    fetchMock.mockReturnValueOnce(start.promise)
    const onCancel = vi.fn(async () => {})
    const connection = useQRConnection({ ...options, onCancel })

    const started = connection.startPairing()
    const id = connection.sessionID.value
    const cancelled = connection.cancelPairing()
    expect(onCancel).not.toHaveBeenCalled()
    start.resolve(new Response(null, { status: 202 }))

    await Promise.all([started, cancelled])
    expect(onCancel).toHaveBeenCalledWith(id)
    expect(connection.status.value).toBe('Disconnected')
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})
