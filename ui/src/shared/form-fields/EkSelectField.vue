<template>
  <EkFormItem 
    :label="field?.label" 
    :helper="field?.helper"
    :helper-link="field?.helper_link"
  >
    <ElSelect 
      :model-value="normalizedModelValue" 
      :placeholder="field?.placeholder"
      :disabled="isDisabled"
      :multiple="field?.multiple"
      :collapse-tags="field?.collapse_tags"
      :collapse-tags-tooltip="field?.collapse_tags_tooltip"
      :clearable="field?.clearable"
      :filterable="field?.filterable"
      :allow-create="field?.allow_create"
      :default-first-option="field?.allow_create"
      :loading="loading"
      style="width: 100%"
      @visible-change="handleVisibleChange"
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
import { computed, inject, ref, watch, type Ref } from 'vue'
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
  multiple?: boolean
  collapse_tags?: boolean
  collapse_tags_tooltip?: boolean
  clearable?: boolean
  filterable?: boolean
  allow_create?: boolean
  options?: string[] | Array<SelectOption>
  remote_select?: {
    endpoint?: string
    method?: string
    query_param?: string
    params?: Record<string, string>
    fetch_on_open?: boolean
  }
  remote_select_format_options?: boolean
  depend_field?: string
  depend_fields?: string[]
  [key: string]: any
}

const props = defineProps<{
  modelValue?: string | string[]
  field?: FieldDef
  item?: any
  formModel?: Record<string, any>
}>()

defineEmits<{
  'update:modelValue': [value: string | string[]]
}>()

const currentWorkflowId = inject<Ref<string> | null>('currentWorkflowId', null)

const normalizedModelValue = computed(() => {
  if (props.field?.multiple) {
    if (Array.isArray(props.modelValue)) return props.modelValue
    if (typeof props.modelValue === 'string' && props.modelValue.trim() !== '') {
      return [props.modelValue]
    }
    return []
  }
  return props.modelValue
})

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

const dependentKeys = computed<string[]>(() => {
  if (Array.isArray(props.field?.depend_fields) && props.field.depend_fields.length > 0) {
    return props.field.depend_fields
  }
  if (props.field?.depend_field) {
    return [props.field.depend_field]
  }
  return []
})

function dependentValues(): Record<string, string> {
  const values: Record<string, string> = {}
  for (const key of dependentKeys.value) {
    values[key] = String(props.formModel?.[key] || '').trim()
  }
  return values
}

const hasAllDependencies = computed(() => {
  const vals = dependentValues()
  return dependentKeys.value.every((key) => !!vals[key])
})

const isDisabled = computed(() => {
  if (props.field?.disabled) return true
  if (dependentKeys.value.length === 0) return false
  return !hasAllDependencies.value
})

const usesWorkflowIdParam = computed(() => {
  const params = props.field?.remote_select?.params
  if (!params) return false
  return Object.values(params).some((v) => String(v) === '$workflow_id')
})

const dependencySignature = computed(() => {
  const vals = dependentValues()
  const parts = dependentKeys.value.map((k) => `${k}=${vals[k]}`)
  if (usesWorkflowIdParam.value) {
    parts.push(`$workflow_id=${currentWorkflowId?.value || ''}`)
  }
  return parts.join('&')
})

function resolveStaticParams(raw: Record<string, string>): Record<string, string> {
  const resolved: Record<string, string> = {}
  for (const [k, v] of Object.entries(raw)) {
    const strVal = String(v)
    if (strVal === '$workflow_id') {
      const wfId = (currentWorkflowId?.value || '').trim()
      if (wfId) {
        resolved[k] = wfId
      }
      continue
    }
    resolved[k] = strVal
  }
  return resolved
}

async function loadRemoteOptions() {
  const remoteConfig = props.field?.remote_select
  const endpoint = remoteConfig?.endpoint

  if (!endpoint) return
  if (dependentKeys.value.length > 0 && !hasAllDependencies.value) {
    remoteOptions.value = []
    return
  }

  const method = (remoteConfig?.method || 'GET').toUpperCase()
  const depVals = dependentValues()
  const staticParams = resolveStaticParams(remoteConfig?.params || {})
  const url = new URL(endpoint, window.location.origin)
  const fetchInit: RequestInit = { method }

  if (method === 'GET' || method === 'HEAD') {
    for (const [k, v] of Object.entries(staticParams)) {
      url.searchParams.set(k, String(v))
    }
    if (dependentKeys.value.length === 1 && remoteConfig?.query_param) {
      const onlyKey = dependentKeys.value[0]
      if (onlyKey && depVals[onlyKey]) {
        url.searchParams.set(remoteConfig.query_param, depVals[onlyKey])
      }
    } else {
      for (const [k, v] of Object.entries(depVals)) {
        if (v) url.searchParams.set(k, v)
      }
    }
  } else {
    fetchInit.headers = { 'Content-Type': 'application/json' }
    fetchInit.body = JSON.stringify({ ...staticParams, ...depVals })
  }

  loading.value = true
  try {
    const res = await fetch(url.toString(), fetchInit)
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

function handleVisibleChange(visible: boolean) {
  if (!visible) return
  if (!props.field?.remote_select?.endpoint) return
  void loadRemoteOptions()
}

watch(
  dependencySignature,
  () => {
    if (!props.field?.remote_select?.endpoint) return
    if (props.field?.remote_select?.fetch_on_open) {
      remoteOptions.value = []
      return
    }
    void loadRemoteOptions()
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
