<template>
  <EkFormItem 
    :label="field?.label" 
    :helper="field?.helper"
    :helper-link="field?.helper_link"
  >
    <ElSelect 
      :model-value="modelValue" 
      :placeholder="field?.placeholder"
      :disabled="isDisabled"
      :clearable="field?.clearable"
      :filterable="field?.filterable"
      :loading="loading"
      style="width: 100%"
      @update:model-value="$emit('update:modelValue', $event)"
    >
      <ElOption 
        v-for="selectValue in options" 
        :key="selectValue.value" 
        :label="isFormatted ? (selectValue.title || '') : (selectValue.label || '')" 
        :value="selectValue.value" 
      >
        <div v-if="isFormatted" class="ek-select-option">
          <el-avatar :size="24" src="https://cube.elemecdn.com/e/fd/0fc7d20532fdaf769a25683617711png.png" shape="circle" />
          <div class="ek-select-option__body">
            <span class="ek-select-option__title">{{ selectValue.title }}</span>
            <span v-if="selectValue.subtitle" class="ek-select-option__subtitle">{{ selectValue.subtitle }}</span>
          </div>
        </div>
      </ElOption>
    </ElSelect>
  </EkFormItem>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElSelect, ElOption } from 'element-plus'
import EkFormItem from './EkFormItem.vue'

interface SelectOption {
  label?: string
  value: string
  avatar?: string
  title?: string
  subtitle?: string
}

interface FieldDef {
  key: string
  label?: string
  helper?: string
  placeholder?: string
  disabled?: boolean
  clearable?: boolean
  filterable?: boolean
  options?: string[] | Array<SelectOption>
  remote_select?: {
    endpoint?: string
    method?: string
    query_param?: string
  }
  remote_select_format_options?: boolean
  depend_field?: string
  [key: string]: any
}

const props = defineProps<{
  modelValue?: string
  field?: FieldDef
  item?: any
  formModel?: Record<string, any>
}>()

defineEmits<{
  'update:modelValue': [value: string]
}>()

const isFormatted = computed(() => !!props.field?.remote_select_format_options)

const loading = ref(false)
const remoteOptions = ref<SelectOption[]>([])

const options = computed<SelectOption[]>(() => {
  const hasRemote = !!props.field?.remote_select?.endpoint
  if (hasRemote) return remoteOptions.value
  const opts = props.field?.options || []
  if (opts.length > 0 && typeof opts[0] === 'string') {
    return (opts as string[]).map((o) => ({ label: o, value: o }))
  }
  return opts as SelectOption[]
})

const isDisabled = computed(() => {
  if (props.field?.disabled) return true
  const dependField = props.field?.depend_field
  if (!dependField) return false
  return !dependentValue()
})

function dependentValue() {
  const key = props.field?.depend_field
  if (!key) return ''
  return String(props.formModel?.[key] || '').trim()
}

async function loadRemoteOptions(value: string) {
  const remoteConfig = props.field?.remote_select
  const endpoint = remoteConfig?.endpoint
  const dependField = props.field?.depend_field

  if (!endpoint) return
  if (dependField && !value) {
    remoteOptions.value = []
    return
  }

  const url = new URL(endpoint, window.location.origin)
  if (dependField && value) {
    const param = remoteConfig?.query_param || dependField
    url.searchParams.set(param, value)
  }

  loading.value = true
  try {
    const res = await fetch(url.toString(), {
      method: remoteConfig?.method || 'GET',
    })
    if (!res.ok) {
      throw new Error(`Failed to load options: ${res.status}`)
    }
    const data = await res.json()
    remoteOptions.value = Array.isArray(data)
      ? data
          .map((item: any) => {
            if (isFormatted.value) {
              return {
                value: String(item.value || ''),
                avatar: item.avatar ? String(item.avatar) : undefined,
                title: String(item.title || item.value || ''),
                subtitle: item.subtitle ? String(item.subtitle) : undefined,
              }
            }
            return {
              label: String(item.label || item.value || ''),
              value: String(item.value || item.label || ''),
            }
          })
          .filter((item) => {
            if (isFormatted.value) return !!item.title && !!item.value
            return !!item.label && !!item.value
          })
      : []
  } catch {
    remoteOptions.value = []
  } finally {
    loading.value = false
  }
}

watch(
  () => dependentValue(),
  (value) => {
    loadRemoteOptions(value)
  },
  { immediate: true }
)

</script>

<style scoped>
.ek-select-option {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.ek-select-option__body {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.ek-select-option__title {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  line-height: 1.3;
}

.ek-select-option__subtitle {
  font-size: 11px;
  color: var(--el-text-color-secondary);
  line-height: 1.2;
}
</style>
