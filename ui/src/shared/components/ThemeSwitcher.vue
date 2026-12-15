<template>
  <el-tooltip :content="'Theme: ' + selectedMode" placement="bottom">
    <el-button circle plain :icon="currentIcon" @click="toggleTheme" />
  </el-tooltip>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { Moon, Sunny, Monitor } from '@element-plus/icons-vue'
import { useStorage } from '@vueuse/core'
import { StorageKeys } from '../utils/storage'

const selectedMode = useStorage(StorageKeys.THEME_MODE, 'auto')

const currentIcon = computed(() => {
  if (selectedMode.value === 'dark') return Moon
  if (selectedMode.value === 'light') return Sunny
  return Monitor
})

const toggleTheme = () => {
  if (selectedMode.value === 'light') {
    selectedMode.value = 'dark'
  } else if (selectedMode.value === 'dark') {
    selectedMode.value = 'auto'
  } else {
    selectedMode.value = 'light'
  }
}
</script>
