<template>
  <ElAlert
    v-if="options.info_alert"
    :title="resolvedText"
    type="info"
    :closable="false"
    :show-icon="false"
    class="ek-text-display__alert"
  />
  <EkFormItem
    v-else-if="hasFormItemWrapper"
    :label="label"
    :helper="helper"
    :helper-link="helperLink"
  >
    <ElInput
      v-if="readonlyInput"
      :model-value="resolvedText"
      readonly
    />
    <p v-else class="ek-text-display__text" :style="textStyle">{{ resolvedText }}</p>
  </EkFormItem>
  <div v-else class="ek-text-display" :style="{ textAlign: textAlign }">
    <ElInput
      v-if="readonlyInput"
      :model-value="resolvedText"
      readonly
    />
    <p v-else class="ek-text-display__text" :style="textStyle">{{ resolvedText }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, type CSSProperties } from 'vue'
import { ElAlert, ElInput } from 'element-plus'
import EkFormItem from './EkFormItem.vue'

interface TextDisplayOptions {
  label?: string
  helper?: string
  helper_link?: { label?: string; url?: string }
  info_alert?: boolean
  readonly_input?: boolean
  template?: unknown
  text?: unknown
  align?: CSSProperties['textAlign']
  size?: CSSProperties['fontSize']
  color?: CSSProperties['color']
  bold?: boolean
}

const props = defineProps<{
  field?: unknown
  formModel?: Record<string, unknown>
  item?: TextDisplayOptions & { options?: TextDisplayOptions }
}>()

const options = computed<TextDisplayOptions>(() => ({
  ...(props.item || {}),
  ...(props.item?.options || {}),
}))

const label = computed(() => options.value.label || '')
const helper = computed(() => options.value.helper || '')
const helperLink = computed(() => options.value.helper_link)
const readonlyInput = computed(() => Boolean(options.value.readonly_input))
const hasFormItemWrapper = computed(() => Boolean(label.value || helper.value))

const resolvedText = computed(() => {
  const rawTemplate = options.value.template ?? options.value.text ?? ''
  const str = String(rawTemplate)
  if (!str) return ''

  const origin = typeof window !== 'undefined' ? window.location.origin : ''
  const model = props.formModel || {}

  return str.replace(/\{\{\s*([^}]+?)\s*\}\}/g, (_, expr: string) => {
    const key = expr.trim()
    if (key === '$origin') return origin
    const val = model[key]
    if (val === undefined || val === null) return ''
    if (Array.isArray(val)) return val.join(',')
    return String(val)
  })
})

const textAlign = computed(() => options.value.align || 'left')

const textStyle = computed(() => ({
  fontSize: options.value.size || '14px',
  color: options.value.color || 'var(--el-text-color-regular)',
  fontWeight: options.value.bold ? 'bold' : 'normal',
  margin: 0,
}))
</script>

<style scoped>
.ek-text-display__alert {
  --el-alert-title-font-size: 13px;
}

.ek-text-display__alert :deep(.el-alert__title) {
  line-height: 18px;
}

.ek-text-display {
  padding: 8px 0;
}

.ek-text-display__text {
  user-select: text;
  word-break: break-all;
}
</style>
