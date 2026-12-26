import { computed } from 'vue'
import { createGlobalState, useColorMode } from '@vueuse/core'
import { Storage, StorageKeys } from '../utils/storage'

type ThemeMode = 'auto' | 'dark' | 'light'

export const useTheme = createGlobalState(() => {
  const themeMode = Storage.use<ThemeMode>(StorageKeys.THEME_MODE, 'auto')
  const mode = useColorMode({ storageRef: themeMode })
  return {
    themeMode,
    isDarkMode: computed(() => mode.value === 'dark'),
  }
})
