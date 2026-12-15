import { computed, ref } from 'vue'

interface QRConnectionOptions {
  qrUrl: string
  statusPollUrl: string
  onCancel?: (sessionID: string) => Promise<void>
  pollIntervalMs?: number
}

interface StatusResponse {
  status?: string
}

function withSession(url: string, sessionID: string): string {
  const separator = url.includes('?') ? '&' : '?'
  return `${url}${separator}session=${encodeURIComponent(sessionID)}`
}

function createSessionID(): string {
  return `conn_${Math.random().toString(36).slice(2, 10)}_${Date.now().toString().slice(-4)}`
}

export function useQRConnection(options: QRConnectionOptions) {
  const qrImage = ref('')
  const status = ref('Disconnected')
  const isConnecting = ref(false)
  const error = ref('')
  const sessionID = ref('')
  let pollingInterval: number | null = null

  const isConnected = computed(() => status.value === 'Connected')

  function stopPolling() {
    if (pollingInterval) {
      window.clearInterval(pollingInterval)
      pollingInterval = null
    }
  }

  function resetState() {
    stopPolling()
    qrImage.value = ''
    status.value = 'Disconnected'
    isConnecting.value = false
    error.value = ''
    sessionID.value = ''
  }

  async function pollStatus(currentSessionID: string) {
    try {
      const response = await fetch(withSession(options.statusPollUrl, currentSessionID))
      if (!response.ok) return

      const data = (await response.json()) as StatusResponse
      status.value = data.status || 'Disconnected'

      if (status.value === 'Connected') {
        isConnecting.value = false
        stopPolling()
      }
    } catch (err) {
      error.value = err instanceof Error ? err.message : 'Failed to poll connection status'
    }
  }

  async function startPairing() {
    resetState()

    const currentSessionID = createSessionID()
    const currentQrImage = `${withSession(options.qrUrl, currentSessionID)}&t=${Date.now()}`

    sessionID.value = currentSessionID
    qrImage.value = currentQrImage
    status.value = 'Pairing'
    isConnecting.value = true

    await new Promise<void>((resolve, reject) => {
      const image = new Image()
      image.onload = () => resolve()
      image.onerror = () => reject(new Error('Failed to load QR code'))
      image.src = currentQrImage
    }).catch((err) => {
      error.value = err instanceof Error ? err.message : 'Failed to load QR code'
      isConnecting.value = false
    })

    if (error.value) return

    pollingInterval = window.setInterval(() => {
      void pollStatus(currentSessionID)
    }, options.pollIntervalMs || 1500)

    await pollStatus(currentSessionID)
  }

  async function cancelPairing() {
    const shouldCancelRemote = Boolean(options.onCancel && sessionID.value && status.value !== 'Connected')
    const currentSessionID = sessionID.value

    stopPolling()

    if (shouldCancelRemote && options.onCancel) {
      try {
        await options.onCancel(currentSessionID)
      } catch (err) {
        error.value = err instanceof Error ? err.message : 'Failed to cancel pairing session'
      }
    }

    resetState()
  }

  return {
    qrImage,
    status,
    isConnecting,
    error,
    sessionID,
    isConnected,
    startPairing,
    cancelPairing,
  }
}
