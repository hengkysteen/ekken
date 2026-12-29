<template>
  <EkFormItem 
    :label="field?.label" 
    :helper="field?.helper"
    :helper-link="field?.helper_link"
    :native-file-picker="field?.native_file_picker"
    :native-directory-picker="field?.native_file_picker_directory"
    :multiple="field?.native_file_picker_multiple"
    :file-extensions="field?.native_file_picker_extensions"
    :credential-picker="field?.credential_picker"
    :credential-provider="field?.credential_provider"
    @file-select="handleFileSelect"
    @credential-select="handleCredentialSelect"
  >
    <EkInput 
      :model-value="modelValue" 
      :type="field?.show_password ? 'password' : field?.input_type"
      :placeholder="field?.placeholder"
      :disabled="field?.disabled"
      :show-password="field?.show_password"
      :aria-describedby="field?.helper_text ? helperTextId : undefined"
      @update:model-value="$emit('update:modelValue', $event)"
    >
      <template v-if="field?.regeneratable && field?.auto_generate_id" #suffix>
        <ElTooltip content="Regenerate" placement="top" :show-after="200">
          <ElIcon style="cursor: pointer; margin-left: 8px;" @click="handleRegenerate">
            <Refresh />
          </ElIcon>
        </ElTooltip>
      </template>
    </EkInput>
    <ElText v-if="field?.helper_text" :id="helperTextId" class="ek-input-field__helper"
      tag="div" size="small" type="info">
      {{ field.helper_text }}
    </ElText>
  </EkFormItem>
</template>

<script setup lang="ts">
import { useId } from 'vue'
import { ElIcon, ElText, ElTooltip } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import EkFormItem from './EkFormItem.vue'
import EkInput from './EkInput.vue'
import { generateRandomID, type AutoGenerateIDConfig } from '@shared/utils/randomId'
import type { Credential } from '@credentials/api'

interface FieldDef {
  key: string
  label?: string
  helper?: string
  helper_link?: { label?: string; url?: string }
  helper_text?: string
  placeholder?: string
  disabled?: boolean
  native_file_picker?: boolean
  native_file_picker_multiple?: boolean
  native_file_picker_directory?: boolean
  native_file_picker_extensions?: string[] | string
  native_file_picker_append_filename?: string
  native_file_picker_filename_by_field?: string
  native_file_picker_filenames?: Record<string, string>
  credential_picker?: boolean
  credential_provider?: string
  input_type?: string
  show_password?: boolean
  auto_generate_id?: boolean | AutoGenerateIDConfig
  regeneratable?: boolean
  [key: string]: unknown
}

const props = defineProps<{
  modelValue?: string
  formModel?: Record<string, unknown>
  field?: FieldDef
  item?: unknown
}>()

const emit = defineEmits<{
  'update:modelValue': [value: string | number]
}>()

const helperTextId = useId()

function formatFilenameTemplate(template: string): string {
  const now = new Date()
  const dd = String(now.getDate()).padStart(2, '0')
  const mm = String(now.getMonth() + 1).padStart(2, '0')
  const yyyy = String(now.getFullYear())
  return template.replace(/\{ddmmyyyy\}/gi, `${dd}${mm}${yyyy}`)
}

function handleFileSelect(path: string | string[]) {
  if (Array.isArray(path)) {
    emit('update:modelValue', path.join(', '))
  } else {
    const field = props.field
    const selector = field?.native_file_picker_filename_by_field
    const selected = selector && props.formModel?.[selector]
    const appendName = (typeof selected === 'string' && field?.native_file_picker_filenames?.[selected])
      || field?.native_file_picker_append_filename
    if (appendName) {
      const sep = path.includes('\\') ? '\\' : '/'
      const base = path.replace(/[\\/]+$/, '')
      emit('update:modelValue', `${base}${sep}${formatFilenameTemplate(appendName)}`)
      return
    }
    emit('update:modelValue', path)
  }
}

function handleCredentialSelect(credential: Credential) {
  emit('update:modelValue', `{{ ${credential.key} }}`)
}

function handleRegenerate() {
  if (!props.field?.auto_generate_id) return
  emit('update:modelValue', generateRandomID(props.field.auto_generate_id))
}
</script>

<style scoped>
.ek-input-field__helper {
  align-self: stretch;
  text-align: start;
}
</style>
