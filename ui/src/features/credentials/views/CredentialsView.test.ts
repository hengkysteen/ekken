import { createApp, nextTick } from 'vue'
import { createPinia } from 'pinia'
import { useWorkflowStore } from '@workflows/workflow/stores/workflow'
import { expect, it, vi } from 'vitest'
import { credentialsApi } from '../api'
import CredentialsView from './CredentialsView.vue'

vi.mock('../components/CredentialDialog.vue', () => ({ default: { render: () => null } }))

it('loads credentials on mount, refresh and connector logout without polling', async () => {
  vi.useFakeTimers()
  const list = vi.spyOn(credentialsApi, 'list').mockResolvedValue([
    { id: 'one', name: 'Test', key: 'test', type: 'connector', tags: [] },
  ])
  vi.spyOn(credentialsApi, 'connectors').mockResolvedValue([])
  const root = document.createElement('div')
  const app = createApp(CredentialsView)
  const stream = new EventTarget()
  vi.stubGlobal('EventSource', class {
    addEventListener = stream.addEventListener.bind(stream)
    close() {}
  })
  const store = useWorkflowStore(createPinia())
  store.connectSSE()
  try {
    app.mount(root)
    await vi.advanceTimersByTimeAsync(12000)
    expect(list).toHaveBeenCalledTimes(1)
    const refresh = Array.from(root.querySelectorAll('button')).find(b => b.textContent?.trim() === 'Refresh')
    expect(refresh).toBeDefined()
    refresh!.click()
    await nextTick()
    expect(list).toHaveBeenCalledTimes(2)
    stream.dispatchEvent(new MessageEvent('connector_session_invalidated', { data: '{}' }))
    expect(list).toHaveBeenCalledTimes(3)
  } finally {
    app.unmount()
    store.disconnectSSE()
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
    vi.useRealTimers()
  }
})
