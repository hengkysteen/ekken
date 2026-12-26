import { describe, it, expect, beforeEach, vi } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { markRaw } from 'vue'

describe('useAppSettingsStore', () => {
  let storage: Record<string, string>

  beforeEach(() => {
    storage = {}
    Object.defineProperty(globalThis, 'localStorage', {
      value: {
        getItem: vi.fn((key: string) => storage[key] ?? null),
        setItem: vi.fn((key: string, value: string) => {
          storage[key] = value
        }),
        removeItem: vi.fn((key: string) => {
          delete storage[key]
        }),
        clear: vi.fn(() => {
          storage = {}
        })
      },
      configurable: true
    })
    vi.resetModules()
    setActivePinia(createPinia())
  })

  async function createStore() {
    const { useAppSettingsStore } = await import('./useAppSettingsStore')
    return useAppSettingsStore()
  }

  it('should initialize with empty settings tabs', async () => {
    const store = await createStore()
    expect(store.settingsTabs).toEqual([])
  })

  it('should add settings tabs', async () => {
    const store = await createStore()
    const mockTab = {
      id: 'test',
      label: 'Test Tab',
      icon: {},
      component: markRaw({ template: '<div>Test</div>' }),
      order: 10
    }

    store.addSettingsTabs([mockTab])
    expect(store.settingsTabs).toHaveLength(1)
    expect(store.settingsTabs[0].id).toBe('test')
  })

  it('should sort settings tabs by order', async () => {
    const store = await createStore()
    const tabs = [
      { id: 'b', label: 'B', icon: {}, component: {}, order: 50 },
      { id: 'a', label: 'A', icon: {}, component: {}, order: 10 },
      { id: 'c', label: 'C', icon: {}, component: {}, order: 100 }
    ]

    store.addSettingsTabs(tabs)
    const sorted = store.sortedSettingsTabs

    expect(sorted[0].id).toBe('a')
    expect(sorted[1].id).toBe('b')
    expect(sorted[2].id).toBe('c')
  })

  it('should use default order if not provided', async () => {
    const store = await createStore()
    const tabs = [
      { id: 'high', label: 'High', icon: {}, component: {}, order: 10 },
      { id: 'none', label: 'None', icon: {}, component: {} }, // Default 99
    ]

    store.addSettingsTabs(tabs)
    const sorted = store.sortedSettingsTabs

    expect(sorted[0].id).toBe('high')
    expect(sorted[1].id).toBe('none')
  })

  it('should restore disabled polling after refresh', async () => {
    localStorage.setItem('settings_enable_polling', 'false')

    const store = await createStore()

    expect(store.enablePolling).toBe(false)
  })

  it('should restore disabled monitoring after refresh', async () => {
    localStorage.setItem('settings_enable_monitoring', JSON.stringify(false))

    const store = await createStore()

    expect(store.enableMonitoring).toBe(false)
  })

  it('continues reading legacy polling intervals in milliseconds', async () => {
    localStorage.setItem('settings_polling_interval', '5000')
    const store = await createStore()
    expect(store.pollingInterval).toBe(5)

    store.saveSettings()
    expect(localStorage.getItem('settings_polling_interval')).toBe('5')
  })

  it('reports a device info failure and clears it after a successful refresh', async () => {
    const store = await createStore()
    const { systemApi } = await import('../api/system')
    const getDeviceInfo = vi.spyOn(systemApi, 'getDeviceInfo')
      .mockRejectedValueOnce(new Error('Metrics temporarily unavailable'))
      .mockResolvedValueOnce({ ...store.deviceInfo, cpu_usage: 42 })

    store.enablePolling = false
    store.startPolling()
    await vi.waitFor(() => expect(store.deviceInfoError).toBe('Metrics temporarily unavailable'))

    store.startPolling()
    await vi.waitFor(() => expect(store.deviceInfoError).toBe(''))
    expect(store.deviceInfo.cpu_usage).toBe(42)
    getDeviceInfo.mockRestore()
  })
})
