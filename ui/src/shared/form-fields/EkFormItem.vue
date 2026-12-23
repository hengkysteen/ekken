<script setup lang="ts">
import { ref, provide } from 'vue'
import { ElMessage, ElTooltip, ElIcon } from 'element-plus'
import { InfoFilled } from '@element-plus/icons-vue'
import CredentialSelector from '@credentials/components/CredentialSelector.vue'
import { request } from '@shared/api/request'
import type { Credential } from '@credentials/api'

const props = defineProps<{
  label?: string
  helper?: string
  helperLink?: { label?: string; url?: string }
  nativeFilePicker?: boolean
  nativeDirectoryPicker?: boolean
  multiple?: boolean
  fileExtensions?: string[] | string
  credentialPicker?: boolean
}>()

const emit = defineEmits<{
  'file-select': [path: string | string[]]
  'credential-select': [credential: Credential]
}>()

const showCredentialSelector = ref(false)

const handleFilePick = async () => {
  const title = props.multiple ? 'Choose Files' : 'Choose File'
  const extensions = Array.isArray(props.fileExtensions)
    ? props.fileExtensions.join(',')
    : props.fileExtensions
  await executePick({ multiple: props.multiple, title, extensions })
}

const handleDirectoryPick = async () => {
  await executePick({ directory: true, multiple: props.multiple, title: 'Choose Folder' })
}

const executePick = async (options: { multiple?: boolean, directory?: boolean, title?: string, extensions?: string }) => {
  try {
    const query = new URLSearchParams()
    if (options.multiple) query.append('multiple', 'true')
    if (options.directory) query.append('directory', 'true')
    if (options.extensions) query.append('extensions', options.extensions)

    const result = await request<string[]>(`/system/file-picker?${query.toString()}`, {
      method: 'POST'
    })

    if (result && result.length > 0) {
      if (props.multiple) {
        emit('file-select', result)
      } else {
        emit('file-select', result[0])
      }
    }
  } catch (e: any) {
    if (e.error === 'cancelled' || (e.message && e.message.toLowerCase().includes('cancel'))) {
      return
    }
    ElMessage.error(e.message || 'Failed to pick item')
  }
}

const handleCredentialPick = () => {
  showCredentialSelector.value = true
}

const handleCredentialSelect = (credential: Credential) => {
  emit('credential-select', credential)
}

// Provide picker actions to child input components
provide('ekFormItem', {
  nativeFilePicker: props.nativeFilePicker,
  nativeDirectoryPicker: props.nativeDirectoryPicker,
  credentialPicker: props.credentialPicker,
  onFilePick: handleFilePick,
  onDirectoryPick: handleDirectoryPick,
  onCredentialPick: handleCredentialPick
})
</script>

<template>
  <div class="ek-form-item">
    <div v-if="label || helper || helperLink?.url" class="ek-form-item__header">
      <div class="ek-form-item__label-group">
        <label v-if="label" class="ek-form-item__label">{{ label }}</label>
        <ElTooltip
          v-if="helper"
          :content="helper"
          placement="top"
          :show-after="150"
          popper-class="ek-form-item-tooltip"
        >
          <button
            type="button"
            class="ek-form-item__tooltip-btn"
            :aria-label="helper"
          >
            <ElIcon class="ek-form-item__tooltip-icon">
              <InfoFilled />
            </ElIcon>
          </button>
        </ElTooltip>
      </div>
      <a
        v-if="helperLink?.url"
        :href="helperLink.url"
        target="_blank"
        rel="noopener noreferrer"
        class="ek-form-item__link"
      >{{ helperLink.label || helperLink.url }}</a>
    </div>

    <slot />

    <CredentialSelector 
      v-if="credentialPicker"
      v-model="showCredentialSelector"
      @select="handleCredentialSelect"
    />
  </div>
</template>

<style scoped>
.ek-form-item {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.ek-form-item__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-height: 20px;
}

.ek-form-item__label-group {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
}

.ek-form-item__label {
  font-size: 14px;
  font-weight: 500;
  line-height: 1.35;
  color: var(--el-text-color-regular);
}

.ek-form-item__tooltip-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--el-text-color-secondary);
  cursor: help;
  flex-shrink: 0;
  line-height: 1;
}

.ek-form-item__tooltip-btn:hover,
.ek-form-item__tooltip-btn:focus-visible {
  color: var(--el-color-primary);
  outline: none;
}

.ek-form-item__tooltip-icon {
  font-size: 14px;
}

.ek-form-item__link {
  font-size: 12px;
  color: var(--el-color-primary);
  text-decoration: none;
  font-weight: 500;
  white-space: nowrap;
}

.ek-form-item__link:hover {
  text-decoration: underline;
}
</style>

<style>
.ek-form-item-tooltip {
  max-width: 260px;
  white-space: normal;
  word-break: break-word;
  line-height: 1.45;
}
</style>
