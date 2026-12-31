import { computed, ref } from 'vue'

interface QRConnectionOptions {
  qrUrl: string
  statusPollUrl: string
  startUrl?: string
  passwordUrl?: string
  confirmUrl?: string
  onCancel?: (sessionID: string) => Promise<void>
  pollIntervalMs?: number
}

interface StatusResponse {
  status?: string
  qr_version?: number
  account?: string
  error?: string
}

function withSession(url: string, sessionID: string): string {
  const separator = url.includes('?') ? '&' : '?'
  return `${url}${separator}session=${encodeURIComponent(sessionID)}`
}

async function post(url: string, body: object) {
  const endpoint = new URL(url, window.location.origin)
  if (endpoint.origin !== window.location.origin) throw new Error('Invalid connector endpoint')
  const response = await fetch(endpoint, {
    method: 'POST',
    redirect: 'error',
    signal: AbortSignal.timeout(15_000),
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (response.ok) return
  const data = (await response.json().catch(() => null)) as { error?: string } | null
  throw new Error(data?.error || 'Connector request failed')
}

export function useQRConnection(options: QRConnectionOptions) {
  const qrImage = ref('')
  const status = ref('Disconnected')
  const isConnecting = ref(false)
  const error = ref('')
  const sessionID = ref('')
  const passwordSubmitting = ref(false)
  const confirming = ref(false)
  const account = ref('')
  const isConnected = computed(() => status.value === 'Connected')
  let pollTimer: number | undefined
  let pollGeneration = 0
  let failures = 0
  let startRequest: Promise<void> | undefined

  function resetState() {
    pollGeneration++
    failures = 0
    window.clearTimeout(pollTimer)
    qrImage.value = ''
    status.value = 'Disconnected'
    isConnecting.value = false
    error.value = ''
    sessionID.value = ''
    passwordSubmitting.value = false
    confirming.value = false
    account.value = ''
  }

  async function pollStatus(currentSessionID: string, confirmError = '') {
    if (sessionID.value !== currentSessionID) return
    const generation = ++pollGeneration
    window.clearTimeout(pollTimer)
    try {
      const response = await fetch(withSession(options.statusPollUrl, currentSessionID), {
        cache: 'no-store', signal: AbortSignal.timeout(10_000),
      })
      if (!response.ok) throw new Error('Failed to poll connection status')
      const data = (await response.json()) as StatusResponse
      if (generation !== pollGeneration) return
      if (!data.status || (options.startUrl && data.status === 'Disconnected')) {
        throw new Error('Pairing session unavailable. Try again.')
      }
      failures = 0
      status.value = data.status === 'LoggedOut' ? 'Failed' : data.status || 'Disconnected'
      error.value = data.error || (status.value === 'Ready' ? confirmError : '')
      account.value = data.account || ''
      if (options.startUrl) {
        qrImage.value = data.qr_version
          ? `${withSession(options.qrUrl, currentSessionID)}&v=${data.qr_version}`
          : ''
      }
      if (status.value === 'Connected' || status.value === 'Failed') {
        isConnecting.value = false
        return
      }
      if (status.value === 'Ready') {
        isConnecting.value = false
        pollTimer = window.setTimeout(() => void pollStatus(currentSessionID, confirmError), 15_000)
        return
      }
    } catch (err) {
      if (generation !== pollGeneration) return
      error.value = confirmError || (err instanceof Error ? err.message : 'Failed to poll connection status')
      if (++failures >= 3) {
        status.value = 'Failed'
        qrImage.value = ''
        isConnecting.value = false
        return
      }
    }
    pollTimer = window.setTimeout(() => void pollStatus(currentSessionID, confirmError), options.pollIntervalMs || 1500)
  }

  async function startPairing() {
    resetState()
    const currentSessionID = `conn_${crypto.randomUUID().replaceAll('-', '')}`
    sessionID.value = currentSessionID
    status.value = 'Pairing'
    isConnecting.value = true

    try {
      if (options.startUrl) {
        startRequest = post(options.startUrl, { session_id: currentSessionID })
        await startRequest
      } else {
        const imageURL = `${withSession(options.qrUrl, currentSessionID)}&t=${Date.now()}`
        qrImage.value = imageURL
        startRequest = new Promise<void>((resolve, reject) => {
          const image = new Image()
          image.onload = () => resolve()
          image.onerror = () => reject(new Error('Failed to load QR code'))
          image.src = imageURL
        })
        await startRequest
      }
    } catch (err) {
      if (sessionID.value !== currentSessionID) return
      error.value = err instanceof Error ? err.message : 'Failed to start pairing'
      status.value = 'Failed'
      isConnecting.value = false
      return
    }
    await pollStatus(currentSessionID)
  }

  async function submitPassword(password: string) {
    const currentSessionID = sessionID.value
    if (!options.passwordUrl || !currentSessionID || status.value !== 'PasswordRequired' || passwordSubmitting.value) return
    passwordSubmitting.value = true
    error.value = ''
    try {
      await post(options.passwordUrl, { session_id: currentSessionID, password })
      if (sessionID.value === currentSessionID && status.value === 'PasswordRequired') status.value = 'Verifying'
    } catch (err) {
      if (sessionID.value === currentSessionID) {
        error.value = err instanceof Error ? err.message : 'Failed to submit password'
      }
    } finally {
      if (sessionID.value === currentSessionID) passwordSubmitting.value = false
    }
  }

  async function confirmPairing() {
    const currentSessionID = sessionID.value
    if (!options.confirmUrl || !currentSessionID || status.value !== 'Ready' || confirming.value) return
    pollGeneration++
    window.clearTimeout(pollTimer)
    confirming.value = true
    error.value = ''
    try {
      startRequest = post(options.confirmUrl, { session_id: currentSessionID })
      await startRequest
      await pollStatus(currentSessionID)
    } catch (err) {
      if (sessionID.value === currentSessionID) {
        const message = err instanceof Error ? err.message : 'Could not confirm this account'
        await pollStatus(currentSessionID, message)
      }
    } finally {
      if (sessionID.value === currentSessionID) confirming.value = false
    }
  }

  async function cancelPairing(preserveConnected = false) {
    const currentSessionID = sessionID.value
    const pending = startRequest
    const shouldCancel = options.onCancel && currentSessionID &&
      (status.value !== 'Connected' || (options.startUrl && !preserveConnected))
    startRequest = undefined
    resetState()
    if (shouldCancel && options.onCancel) {
      // Keep cancellation ordered after the request that allocates the session.
      await pending?.catch(() => undefined)
      await options.onCancel(currentSessionID)
    }
  }

  return {
    qrImage, status, isConnecting, error, sessionID, isConnected, passwordSubmitting,
    account, confirming, startPairing, submitPassword, confirmPairing, cancelPairing,
  }
}
