import { effectScope, nextTick } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Storage, StorageKeys, migrateOldSettings } from './storage'

const LEGACY_KEY = 'ekken-workflow-settings'
const MIGRATED_KEY = `${LEGACY_KEY}-migrated`

beforeEach(() => localStorage.clear())

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('migrateOldSettings', () => {
  it('fills only missing edge preferences and copies false values', () => {
    localStorage.setItem(LEGACY_KEY, JSON.stringify({ edgeStyle: 'straight', edgeAnimated: false }))
    localStorage.setItem(StorageKeys.EDGE_STYLE, 'smoothstep')

    migrateOldSettings()

    expect(localStorage.getItem(StorageKeys.EDGE_STYLE)).toBe('smoothstep')
    expect(localStorage.getItem(StorageKeys.EDGE_ANIMATED)).toBe('false')
    expect(localStorage.getItem(MIGRATED_KEY)).toBe('true')
  })

  it('honors the existing migration marker after reload', () => {
    localStorage.setItem(LEGACY_KEY, JSON.stringify({ edgeStyle: 'straight', edgeAnimated: false }))
    localStorage.setItem(MIGRATED_KEY, 'true')
    localStorage.setItem(StorageKeys.EDGE_ANIMATED, 'true')

    migrateOldSettings()

    expect(localStorage.getItem(StorageKeys.EDGE_STYLE)).toBeNull()
    expect(localStorage.getItem(StorageKeys.EDGE_ANIMATED)).toBe('true')
  })

  it('converts the system theme without a legacy workflow settings record', () => {
    localStorage.setItem(StorageKeys.THEME_MODE, 'system')

    migrateOldSettings()

    expect(localStorage.getItem(StorageKeys.THEME_MODE)).toBe('auto')
  })

  it('lets the theme read migrated settings on first use and share subsequent changes', async () => {
    localStorage.setItem(StorageKeys.THEME_MODE, 'system')
    const { useTheme } = await import('../composables/useTheme')
    expect(localStorage.getItem(StorageKeys.THEME_MODE)).toBe('system')

    migrateOldSettings()
    const theme = useTheme()
    expect(theme.themeMode.value).toBe('auto')

    try {
      theme.themeMode.value = 'dark'
      await nextTick()
      expect(useTheme().isDarkMode.value).toBe(true)
      expect(localStorage.getItem(StorageKeys.THEME_MODE)).toBe('dark')
      expect(document.documentElement.classList.contains('dark')).toBe(true)
    } finally {
      theme.themeMode.value = 'light'
      await nextTick()
      document.documentElement.classList.remove('light')
    }
  })

  it('can retry an incomplete migration without replacing an intervening change', () => {
    const backing = localStorage
    backing.setItem(LEGACY_KEY, JSON.stringify({ edgeStyle: 'straight', edgeAnimated: 'false' }))
    const error = vi.spyOn(console, 'error').mockImplementation(() => {})
    vi.stubGlobal('localStorage', {
      getItem: (key: string) => backing.getItem(key),
      setItem(key: string, value: string) {
        if (key === StorageKeys.EDGE_ANIMATED) throw new Error('Storage unavailable')
        backing.setItem(key, value)
      },
    })

    migrateOldSettings()
    expect(error).toHaveBeenCalledOnce()
    expect(backing.getItem(MIGRATED_KEY)).toBeNull()
    vi.unstubAllGlobals()
    backing.setItem(StorageKeys.EDGE_STYLE, 'smoothstep')

    migrateOldSettings()

    expect(backing.getItem(StorageKeys.EDGE_STYLE)).toBe('smoothstep')
    expect(backing.getItem(StorageKeys.EDGE_ANIMATED)).toBe('false')
    expect(backing.getItem(MIGRATED_KEY)).toBe('true')
  })
})

describe('Storage', () => {
  it('reads quoted legacy booleans and writes plain booleans', () => {
    localStorage.setItem(StorageKeys.ENABLE_MONITORING, '"false"')
    expect(Storage.getBoolean(StorageKeys.ENABLE_MONITORING, true)).toBe(false)
    expect(Storage.getBoolean(StorageKeys.ENABLE_POLLING, true)).toBe(true)

    Storage.set(StorageKeys.ENABLE_MONITORING, true)
    expect(localStorage.getItem(StorageKeys.ENABLE_MONITORING)).toBe('true')
  })

  it('keeps the stored format and updates a reactive preference', async () => {
    localStorage.setItem(StorageKeys.SIDEBAR_COLLAPSED, 'true')
    const scope = effectScope()
    try {
      const collapsed = scope.run(() => Storage.use<boolean>(StorageKeys.SIDEBAR_COLLAPSED, false))!
      expect(collapsed.value).toBe(true)

      collapsed.value = false
      await nextTick()

      expect(localStorage.getItem(StorageKeys.SIDEBAR_COLLAPSED)).toBe('false')
    } finally {
      scope.stop()
    }
  })
})
