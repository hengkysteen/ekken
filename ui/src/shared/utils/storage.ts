import { useStorage } from '@vueuse/core'

const LEGACY_WORKFLOW_SETTINGS = 'ekken-workflow-settings'
const WORKFLOW_SETTINGS_MIGRATED = `${LEGACY_WORKFLOW_SETTINGS}-migrated`

export const StorageKeys = {
  THEME_MODE: 'ekken-theme-mode',
  SIDEBAR_COLLAPSED: 'ekken-sidebar-collapsed',
  SIDEBAR_RIGHT_COLLAPSED: 'ekken-sidebar-right-collapsed',
  PROFILE_UNLOCKED: 'ekken-profile-unlocked',
  CANVAS_DRAFT: (id: string) => `ekken-canvas-${id}`,
  EDGE_STYLE: 'ekken-edge-style',
  EDGE_ANIMATED: 'ekken-edge-animated',
  ENABLE_MONITORING: 'settings_enable_monitoring',
  ENABLE_POLLING: 'settings_enable_polling',
  POLLING_INTERVAL: 'settings_polling_interval',
}

export const Storage = {
  use<T extends string | boolean | number>(key: string, fallback: T) {
    return useStorage<T>(key, fallback, undefined, {
      onError: error => console.error(`[Storage] Error syncing key "${key}":`, error),
    })
  },

  /**
   * Get and parse data from localStorage
   */
  get<T>(key: string): T | null {
    try {
      const val = localStorage.getItem(key)
      if (val === null || val === 'undefined') return null

      // Try parsing as JSON first
      try {
        const parsed = JSON.parse(val)
        return parsed as T
      } catch {
        // Fallback for simple strings that are not JSON
        return val as unknown as T
      }
    } catch (e) {
      console.error(`[Storage] Error reading key "${key}":`, e)
      return null
    }
  },

  getBoolean(key: string, fallback: boolean): boolean {
    const value = this.get<unknown>(key)
    if (value === true || value === 'true') return true
    if (value === false || value === 'false') return false
    return fallback
  },

  /**
   * Set data to localStorage with automatic stringification
   */
  set<T>(key: string, val: T): void {
    try {
      const raw = typeof val === 'string' ? val : JSON.stringify(val)
      localStorage.setItem(key, raw)
    } catch (e) {
      console.error(`[Storage] Error writing key "${key}":`, e)
    }
  },

  /**
   * Remove a specific key
   */
  remove(key: string): void {
    localStorage.removeItem(key)
  },

  /**
   * Clear all frontend data associated with a specific workflow
   */
  clearWorkflowData(id: string): void {
    this.remove(StorageKeys.CANVAS_DRAFT(id))
  }
}

export function migrateOldSettings(): void {
  try {
    const storage = localStorage
    const theme = storage.getItem(StorageKeys.THEME_MODE)
    if (theme === 'system' || theme === '"system"') {
      storage.setItem(StorageKeys.THEME_MODE, 'auto')
    }

    if (storage.getItem(WORKFLOW_SETTINGS_MIGRATED) === 'true') return
    const raw = storage.getItem(LEGACY_WORKFLOW_SETTINGS)
    if (raw === null) return

    let legacy: unknown
    try {
      legacy = JSON.parse(raw)
    } catch {
      return
    }
    if (typeof legacy !== 'object' || legacy === null || Array.isArray(legacy)) return

    if ('edgeStyle' in legacy && typeof legacy.edgeStyle === 'string' && legacy.edgeStyle &&
        storage.getItem(StorageKeys.EDGE_STYLE) === null) {
      storage.setItem(StorageKeys.EDGE_STYLE, legacy.edgeStyle)
    }
    if ('edgeAnimated' in legacy && storage.getItem(StorageKeys.EDGE_ANIMATED) === null) {
      const value = legacy.edgeAnimated
      if (typeof value === 'boolean' || value === 'true' || value === 'false') {
        storage.setItem(StorageKeys.EDGE_ANIMATED, String(value))
      }
    }
    storage.setItem(WORKFLOW_SETTINGS_MIGRATED, 'true')
  } catch (error) {
    console.error('[Storage] Error migrating legacy preferences:', error)
  }
}
