<template>
  <div class="ek-dynamic-form">
    <template v-for="(row, rowIdx) in renderedRows" :key="rowIdx">
      <ElRow v-if="row.length" :gutter="16">
        <ElCol v-for="field in row" :key="field.item.key" :span="field.span">
          <component v-if="field.hasModel" :is="field.component"
            :model-value="field.value"
            @update:model-value="updateField(field.item.key, $event)"
            :field="field.definition"
            :form-model="formValues"
            :item="field.item" />
          <component v-else :is="field.component"
            :field="field.definition"
            :form-model="formValues"
            :item="field.item" />
        </ElCol>
      </ElRow>
    </template>

    <!-- Render global fields not in form layout -->
    <ElCollapse v-if="unrenderedGlobalFields.length > 0" class="advanced-settings">
      <ElCollapseItem title="Advanced Settings" name="advanced">
        <ElRow v-for="field in unrenderedGlobalFields" :key="field.key" :gutter="16">
          <ElCol :span="24">
            <component :is="getComponent(undefined, getFieldFromAll(field.key).type)"
              :model-value="modelValue ? modelValue[field.key] : field.value"
              @update:model-value="updateGlobalField(field.key, $event)"
              :field="{ ...field, value: (modelValue ? modelValue[field.key] : field.value) }"
              :form-model="formValues"
              :item="{ key: field.key, component: getDefaultComponent(field.type) }" />
          </ElCol>
        </ElRow>
      </ElCollapseItem>
    </ElCollapse>
  </div>
</template>

<script setup lang="ts">
import { computed, type Component } from 'vue'
import { ElRow, ElCol, ElCollapse, ElCollapseItem } from 'element-plus'
import EkInputField from '@shared/form-fields/EkInputField.vue'
import EkNumberField from '@shared/form-fields/EkNumberField.vue'
import EkSelectField from '@shared/form-fields/EkSelectField.vue'
import EkTextareaField from '@shared/form-fields/EkTextareaField.vue'
import EkRadioField from '@shared/form-fields/EkRadioField.vue'
import EkSliderField from '@shared/form-fields/EkSliderField.vue'
import EkSwitchField from '@shared/form-fields/EkSwitchField.vue'
import EkJsonEditorField from '@shared/form-fields/EkJsonEditorField.vue'
import EkColorPickerField from '@shared/form-fields/EkColorPickerField.vue'
import EkDatePickerField from '@shared/form-fields/EkDatePickerField.vue'
import EkTimePickerField from '@shared/form-fields/EkTimePickerField.vue'
import EkTextDisplay from '@shared/form-fields/EkTextDisplay.vue'
import EkRemoteGroupsField from '@shared/form-fields/EkRemoteGroupsField.vue'
import { evaluateVisibleIf } from '@workflows/node/utils/visibility'
import type { ActionFieldValue, NodeAction, NodeField, AutoLayout } from '@workflows/node/types/node'

const props = defineProps<{
  modelValue?: Record<string, ActionFieldValue>
  layout?: AutoLayout[][]
  fields?: NodeAction['fields']
  globalFields?: NodeField[]
}>()

const emit = defineEmits<{
  'update:modelValue': [value: Record<string, ActionFieldValue>]
  'update:field': [key: string, value: ActionFieldValue]
  'update:global-field': [key: string, value: ActionFieldValue]
}>()

function updateField(key: string, value: ActionFieldValue) {
  if (props.modelValue) {
    emit('update:modelValue', { ...props.modelValue, [key]: value })
  }
  emit('update:field', key, value)
}

function updateGlobalField(key: string, value: ActionFieldValue) {
  if (props.modelValue) {
    emit('update:modelValue', { ...props.modelValue, [key]: value })
  }
  emit('update:global-field', key, value)
}

// Merge global fields with action fields for rendering
const allFields = computed(() => {
  const fields = [...(props.fields || [])]

  if (props.globalFields) {
    props.globalFields.forEach(gf => {
      if (!fields.find(f => f.key === gf.key)) {
        fields.push(gf)
      }
    })
  }

  return fields
})

const fieldsByKey = computed(() => {
  const fields = new Map<string, NodeAction['fields'][number]>()
  for (const field of allFields.value) {
    if (!fields.has(field.key)) fields.set(field.key, field)
  }
  return fields
})

const formValues = computed(() => {
  const values: Record<string, ActionFieldValue> = {}
  allFields.value.forEach(field => {
    values[field.key] = field.value
  })
  return { ...values, ...(props.modelValue || {}) }
})

// Find global fields that are not in form layout
const unrenderedGlobalFields = computed(() => {
  if (!props.globalFields || !props.layout) return props.globalFields || []

  const renderedKeys = new Set<string>()
  props.layout.forEach(row => {
    row.forEach(item => renderedKeys.add(item.key))
  })

  return props.globalFields.filter(f => !renderedKeys.has(f.key))
})

const componentMap: Record<string, Component> = {
  input: EkInputField,
  number: EkNumberField,
  'number-s1': EkNumberField,
  'number-s2': EkNumberField,
  select: EkSelectField,
  textarea: EkTextareaField,
  radio: EkRadioField,
  slider: EkSliderField,
  switch: EkSwitchField,
  jsonEditor: EkJsonEditorField,
  colorPicker: EkColorPickerField,
  datePicker: EkDatePickerField,
  timePicker: EkTimePickerField,
  text: EkTextDisplay,
  remote_groups: EkRemoteGroupsField,
}

const renderedRows = computed(() => (props.layout ?? []).map(row => {
  const visibleItems = row.filter(item => evaluateVisibleIf(item.options?.visible_if, formValues.value))
  const total = visibleItems.reduce((sum, item) => sum + (item.flex || 0), 0)
  return visibleItems.map(item => {
    const field = getFieldFromAll(item.key)
    const value = props.modelValue ? props.modelValue[item.key] : field.value
    return {
      item: { ...item, options: item.options || {} },
      value,
      definition: { ...field, value, ...item.options },
      component: getComponent(item.component, field.type),
      hasModel: isInputComponent(item.component),
      span: total === 0 ? 24 : Math.round((item.flex / total) * 24),
    }
  })
}))

function getComponent(component: string | undefined, type: string | undefined): Component {
  return componentMap[component || getDefaultComponent(type)] || EkInputField
}

function getDefaultComponent(type?: string): string {
  if (type === 'number') return 'number'
  if (type === 'select') return 'select'
  return 'input'
}

function getFieldFromAll(key: string): NodeAction['fields'][number] {
  const field = fieldsByKey.value.get(key)
  if (!field) return { key, type: 'string', label: key, value: '' }

  return field.value === undefined ? { ...field, value: '' } : field
}

function isInputComponent(component?: string): boolean {
  // Non-input components that don't need v-model
  const nonInputComponents = ['text', 'button', 'divider', 'alert', 'remote_groups']
  return !nonInputComponents.includes(component || '')
}
</script>

<style scoped>
.ek-dynamic-form {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
</style>
