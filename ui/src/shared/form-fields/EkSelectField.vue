<template>
  <EkFormItem 
    :label="field?.label" 
    :helper="field?.helper"
    :helper-link="field?.helper_link"
  >
    <div v-if="remoteError" class="ek-select-error" role="alert">{{ remoteError }}</div>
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
      :aria-describedby="field?.helper_text ? helperTextId : undefined"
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
          <el-avatar v-if="selectValue.avatar" :size="24" :src="selectValue.avatar" shape="circle" />
          <div class="ek-select-option__body">
            <span class="ek-select-option__title">{{ selectValue.title }}</span>
            <span v-if="selectValue.subtitle" class="ek-select-option__subtitle">{{ selectValue.subtitle }}</span>
          </div>
        </div>
      </ElOption>
    </ElSelect>
    <ElText v-if="field?.helper_text" :id="helperTextId" tag="div" size="small" type="info">
      {{ field.helper_text }}
    </ElText>
  </EkFormItem>
</template>

<script setup lang="ts">
import { computed, useId } from 'vue'
import { ElAvatar, ElSelect, ElOption, ElText } from 'element-plus'
import EkFormItem from './EkFormItem.vue'
import { useRemoteFieldOptions, type RemoteFieldConfig } from './useRemoteFieldOptions'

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
  helper_text?: string
  helper_link?: { label?: string; url?: string }
  placeholder?: string
  disabled?: boolean
  multiple?: boolean
  collapse_tags?: boolean
  collapse_tags_tooltip?: boolean
  clearable?: boolean
  filterable?: boolean
  allow_create?: boolean
  options?: string[] | Array<SelectOption>
  remote_select?: RemoteFieldConfig
  remote_select_format_options?: boolean
  depend_field?: string
  depend_fields?: string[]
  [key: string]: unknown
}

const props = defineProps<{
  modelValue?: string | string[]
  field?: FieldDef
  item?: unknown
  formModel?: Record<string, unknown>
}>()

defineEmits<{
  'update:modelValue': [value: string | string[]]
}>()

const helperTextId = useId()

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

const { options: remoteOptions, loading, error: remoteError, hasAllDependencies, load } = useRemoteFieldOptions<SelectOption>(
  () => ({
    config: props.field?.remote_select,
    dependField: props.field?.depend_field,
    dependFields: props.field?.depend_fields,
    formModel: props.formModel,
  }),
  normalizeRemoteOptions,
)

const options = computed<SelectOption[]>(() => {
  const hasRemote = !!props.field?.remote_select?.endpoint
  if (hasRemote) return remoteOptions.value
  const opts = props.field?.options || []
  if (opts.length > 0 && typeof opts[0] === 'string') {
    return (opts as string[]).map((o) => ({ label: o, value: o }))
  }
  return opts as SelectOption[]
})

const isDisabled = computed(() => Boolean(props.field?.disabled) || !hasAllDependencies.value)

function normalizeRemoteOptions(items: unknown[]): SelectOption[] {
  const options: SelectOption[] = []
  for (const item of items) {
    if (!item || typeof item !== 'object') continue
    const { value, title, subtitle, avatar, label } = item as Record<string, unknown>
    if (isFormatted.value) {
      const option = {
        value: String(value || ''),
        title: String(title || value || ''),
        avatar: avatar ? String(avatar) : undefined,
        subtitle: subtitle ? String(subtitle) : undefined,
      }
      if (option.title && option.value) options.push(option)
    } else {
      const option = { label: String(label || value || ''), value: String(value || label || '') }
      if (option.label && option.value) options.push(option)
    }
  }
  return options
}

function handleVisibleChange(visible: boolean) {
  if (visible && props.field?.remote_select?.endpoint) void load()
}
</script>

<style scoped>
.ek-select-error {
  color: var(--el-color-danger);
  font-size: 12px;
  overflow-wrap: anywhere;
}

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
