import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import type { SettingsTab } from '../../core/types/module'
import { systemApi as api } from '../api/system'
import type { DeviceInfo } from '../api/system'
import { Storage, StorageKeys } from '../utils/storage'
import { getErrorMessage } from '../utils/getErrorMessage'

export const useAppSettingsStore = defineStore('appSettings', () => {
  const settingsTabs = ref<SettingsTab[]>([])

  // Resource Monitoring Settings
  const enableMonitoring = ref(Storage.getBoolean(StorageKeys.ENABLE_MONITORING, true))
  const enablePolling = ref(Storage.getBoolean(StorageKeys.ENABLE_POLLING, true))

  // Fix: Handle migration from ms to seconds
  const savedInterval = Number(Storage.get<string | number>(StorageKeys.POLLING_INTERVAL))
  const pollingInterval = ref(savedInterval >= 500 ? savedInterval / 1000 : (savedInterval || 5))

  const deviceInfo = ref<DeviceInfo>({
    os: '', arch: '', hostname: '', cpu_model: '', cpu_cores: 0, cpu_usage: 0,
    ram_total: 0, ram_used: 0, ram_free: 0, ram_usage: 0, uptime: 0
  })
  const deviceInfoError = ref('')

  let pollInterval: ReturnType<typeof setInterval> | null = null
  let deviceInfoRequest = 0
  let latestDeviceInfoResult = 0

  const saveSettings = () => {
    Storage.set(StorageKeys.ENABLE_MONITORING, enableMonitoring.value)
    Storage.set(StorageKeys.ENABLE_POLLING, enablePolling.value)
    Storage.set(StorageKeys.POLLING_INTERVAL, pollingInterval.value)
  }

  const fetchDeviceInfo = async () => {
    const requestId = ++deviceInfoRequest
    try {
      const info = await api.getDeviceInfo()
      if (requestId < latestDeviceInfoResult) return
      latestDeviceInfoResult = requestId
      deviceInfo.value = info
      deviceInfoError.value = ''
    } catch (err) {
      if (requestId < latestDeviceInfoResult) return
      latestDeviceInfoResult = requestId
      deviceInfoError.value = getErrorMessage(err, 'Failed to load system metrics')
    }
  }

  const startPolling = () => {
    // If master switch is off, do absolutely nothing
    if (!enableMonitoring.value) return

    // Fetch once
    fetchDeviceInfo()

    if (pollInterval || !enablePolling.value) return
    pollInterval = setInterval(fetchDeviceInfo, pollingInterval.value * 1000)
  }

  const stopPolling = () => {
    if (pollInterval) {
      clearInterval(pollInterval)
      pollInterval = null
    }
  }

  const restartPolling = () => {
    stopPolling()
    if (enablePolling.value) {
      startPolling()
    }
  }

  const addSettingsTabs = (tabs: SettingsTab[]) => {
    settingsTabs.value.push(...tabs)
  }

  const sortedSettingsTabs = computed(() => {
    return [...settingsTabs.value].sort((a, b) => (a.order ?? 99) - (b.order ?? 99))
  })

  return {
    settingsTabs,
    enableMonitoring,
    enablePolling,
    pollingInterval,
    deviceInfo,
    deviceInfoError,
    saveSettings,
    startPolling,
    stopPolling,
    restartPolling,
    addSettingsTabs,
    sortedSettingsTabs
  }
})
