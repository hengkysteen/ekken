<template>
  <EkFormItem :label="field?.label" :helper="field?.helper">
    <ElDatePicker :model-value="modelValue" :placeholder="field?.placeholder" :disabled="field?.disabled"
      :type="field?.picker_type || 'date'" :format="field?.format" :value-format="field?.value_format"
      style="width: 100%" @update:model-value="$emit('update:modelValue', $event)" />
  </EkFormItem>
</template>

<script setup lang="ts">
import { ElDatePicker, type DatePickerType } from 'element-plus'
import EkFormItem from './EkFormItem.vue'

interface FieldDef {
  key: string
  label?: string
  helper?: string
  placeholder?: string
  disabled?: boolean
  picker_type?: DatePickerType
  format?: string
  value_format?: string
  [key: string]: unknown
}

defineProps<{
  modelValue?: string | Date
  field?: FieldDef
  item?: unknown
}>()

defineEmits<{
  'update:modelValue': [value: string | Date]
}>()
</script>
