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

  it('shows the account and waits for confirmation before connecting', async () => {
    const confirmUrl = '/api/credentials/connectors/service/example/confirm'
    fetchMock
      .mockResolvedValueOnce(new Response(null, { status: 202 }))
      .mockResolvedValueOnce(Response.json({ status: 'Ready', account: 'Example account' }))
      .mockResolvedValueOnce(new Response(null, { status: 202 }))
      .mockResolvedValueOnce(Response.json({ status: 'Connected' }))
    const connection = useQRConnection({ ...options, confirmUrl })

    await connection.startPairing()
    expect(connection.status.value).toBe('Ready')
    expect(connection.account.value).toBe('Example account')
    expect(connection.isConnected.value).toBe(false)
    await vi.advanceTimersByTimeAsync(500)
    expect(fetchMock).toHaveBeenCalledTimes(2)

    await connection.confirmPairing()
    expect(new URL(String(fetchMock.mock.calls[2][0])).pathname).toBe(confirmUrl)
    expect(fetchMock.mock.calls[2][1]?.body).toBe(JSON.stringify({ session_id: connection.sessionID.value }))
    expect(connection.isConnected.value).toBe(true)
  })

  it('reads the reason from connector status after confirmation is rejected', async () => {
    fetchMock
      .mockResolvedValueOnce(new Response(null, { status: 202 }))
      .mockResolvedValueOnce(Response.json({ status: 'Ready' }))
      .mockResolvedValueOnce(Response.json({ error: 'Connector request failed' }, { status: 502 }))
      .mockResolvedValueOnce(Response.json({ status: 'Failed', error: 'Account already connected' }))
    const connection = useQRConnection({ ...options, confirmUrl: '/confirm' })

    await connection.startPairing()
    await connection.confirmPairing()
    expect(connection.status.value).toBe('Failed')
    expect(connection.error.value).toBe('Account already connected')
  })

  it.each(['Disconnected', 'offline'])('stops retrying after repeated %s responses', async (mode) => {
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 202 }))
      .mockImplementation(async () => {
        if (mode === 'offline') throw new Error('Offline')
        return Response.json({ status: mode })
      })
    const connection = useQRConnection(options)
    await connection.startPairing()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(connection.status.value).toBe('Failed')
    expect(connection.isConnecting.value).toBe(false)
    expect(fetchMock).toHaveBeenCalledTimes(4)
  })

  it('detects expiry while waiting for confirmation', async () => {
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 202 }))
      .mockResolvedValueOnce(Response.json({ status: 'Ready' }))
      .mockResolvedValueOnce(Response.json({ status: 'Failed', error: 'Expired' }))
    const connection = useQRConnection(options)
    await connection.startPairing()
    await vi.advanceTimersByTimeAsync(30_000)
    expect(connection.status.value).toBe('Failed')
    expect(connection.error.value).toBe('Expired')
    expect(fetchMock).toHaveBeenCalledTimes(3)
  })

  it('ignores an old Ready check that finishes after confirmation', async () => {
    const pending = Promise.withResolvers<Response>()
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 202 }))
      .mockResolvedValueOnce(Response.json({ status: 'Ready' }))
      .mockReturnValueOnce(pending.promise)
      .mockResolvedValueOnce(new Response(null, { status: 202 }))
      .mockResolvedValueOnce(Response.json({ status: 'Connected' }))
    const connection = useQRConnection({ ...options, confirmUrl: '/confirm' })
    await connection.startPairing()
    await vi.advanceTimersByTimeAsync(15_000)
    await connection.confirmPairing()
    pending.resolve(Response.json({ status: 'Failed' }))
    await vi.advanceTimersByTimeAsync(30_000)
    expect(connection.status.value).toBe('Connected')
    expect(fetchMock).toHaveBeenCalledTimes(5)
  })

  it('cancels an unsaved Ready session and stops status checks', async () => {
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 202 }))
      .mockResolvedValueOnce(Response.json({ status: 'Ready' }))
    const onCancel = vi.fn(async () => {})
    const connection = useQRConnection({ ...options, onCancel })
    await connection.startPairing()
    const id = connection.sessionID.value
    await connection.cancelPairing()
    await vi.advanceTimersByTimeAsync(30_000)
    expect(onCancel).toHaveBeenCalledWith(id)
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })
})
