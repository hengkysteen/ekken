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
    @file-select="handleFileSelect"
    @credential-select="handleCredentialSelect"
  >
    <EkInput 
      :model-value="modelValue" 
      :placeholder="field?.placeholder"
      :disabled="field?.disabled"
      @update:model-value="$emit('update:modelValue', $event)"
    />
  </EkFormItem>
</template>

<script setup lang="ts">
import EkFormItem from './EkFormItem.vue'
import EkInput from './EkInput.vue'
import type { Credential } from '@credentials/api'

interface FieldDef {
  key: string
  label?: string
  helper?: string
  placeholder?: string
  disabled?: boolean
  native_file_picker?: boolean
  native_file_picker_multiple?: boolean
  native_file_picker_directory?: boolean
  native_file_picker_extensions?: string[] | string
  native_file_picker_append_filename?: string
  credential_picker?: boolean
  [key: string]: any
}

const props = defineProps<{
  modelValue?: string
  field?: FieldDef
  item?: any
}>()

const emit = defineEmits<{
  'update:modelValue': [value: string | number]
}>()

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
    const appendName = props.field?.native_file_picker_append_filename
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
</script>
