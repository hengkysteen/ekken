<template>
  <el-dialog v-model="isVisible" title="Configure" width="520px" class="node-config-dialog"
    @closed="$emit('after-leave')">
    <div>
      <el-space alignment="center" :size="12">
        <el-image v-if="nodeIconUrl" :src="nodeIconUrl" fit="contain" :style="nodeIconStyle" />
        <el-space direction="vertical" alignment="start" :size="2">
          <el-space :size="6" alignment="center">
            <el-text tag="strong">{{ nodeLabel }}</el-text>
            <el-text tag="span" size="small" type="info">({{ nodeTypeDisplay }})</el-text>
          </el-space>
          <el-text v-if="nodeDescription" tag="span" size="small" type="info">{{ nodeDescription }}</el-text>
        </el-space>
      </el-space>
      <el-divider />
      <el-alert v-if="node?.data?.needsReview" type="warning" :closable="false" title="Version mismatch" class="mb-4">
        loaded {{ formatVersion(node.data.version) }}, installed {{ formatVersion(node.data.installedVersion) }}.
        Please check your data.
      </el-alert>
      <div>
        <component :is="specificComponent" v-if="node" :key="node.id" ref="nodeCompRef" :node="node"
          @action-change="handleActionChange" />
      </div>
      <template v-if="currentActionHasResponse">
        <el-form class="mt-4" label-position="top">
          <el-row :gutter="20">
            <el-col :span="12">
              <el-form-item label="Response variable">
                <el-input v-model="responseVar" placeholder="e.g. my_data" />
                <el-text tag="div" size="small" type="info">
                  Save this node's response to a variable.
                </el-text>
              </el-form-item>
            </el-col>
            <el-col :span="12">
              <el-form-item label="Response type">
                <el-input :model-value="responseTypeDisplay" readonly disabled />
                <el-text tag="div" size="small" type="info">
                  The media type of this action's response.
                </el-text>
              </el-form-item>
            </el-col>
          </el-row>
        </el-form>
      </template>
    </div>
    <template #footer>
      <el-space class="mt-4">
        <el-button @click="onClose">Cancel</el-button>
        <el-button type="primary" :icon="Check" @click="onSave">Save Configure</el-button>
      </el-space>
    </template>
  </el-dialog>
</template>
<script setup lang="ts">
import { ref, computed, watch, shallowRef, provide, type Component } from 'vue'
import { ElMessage } from 'element-plus'
import { Check } from '@element-plus/icons-vue'
import { getNodeFormComponent } from '@workflows/node/nodes/registry'
import { validateNodeConfig } from '@workflows/node/utils/validation'
import { getActionBlueprint, getActionType } from '@workflows/node/utils/node'
import { evaluateVisibleIf } from '@workflows/node/utils/visibility'
import { useTheme } from '@shared/composables/useTheme'
import type { ActionFieldValue, NodeAction, NodeDefinition, NodeFormComponent, NodeFormProps } from '@workflows/node/types/node'

const props = withDefaults(defineProps<{
  visible?: boolean
  node?: NodeFormProps['node'] | null
  catalog?: NodeDefinition[]
  workflowId?: string
}>(), { visible: false, node: null, catalog: () => [], workflowId: '' })
provide('nodeCatalog', props.catalog)
const emit = defineEmits<{
  'update:visible': [visible: boolean]
  save: [config: { id: string; action: NodeAction; label: string }]
  close: []
  'after-leave': []
}>()
const nodeCompRef = ref<Pick<NodeFormComponent, 'getData'> | null>(null)
const specificComponent = shallowRef<Component | null>(null)
const responseVar = ref('')
provide('nodeResponseVar', responseVar)
provide('currentWorkflowId', computed(() => props.workflowId || ''))
const isVisible = computed({
  get: () => props.visible,
  set: (value) => emit('update:visible', value),
})
const nodeLabel = computed(() => props.node?.data?.label || 'Node')
const nodeTypeDisplay = computed(() => props.node?.data?.nodeType || props.node?.type || 'unknown')
const nodeIconUrl = computed(() => props.node?.data?.icon || null)
const nodeDescription = computed(() => props.node?.data?.description || '')
const { isDarkMode: isDark } = useTheme()
const nodeIconStyle = computed(() => ({
  width: '32px',
  height: '32px',
  filter: isDark.value ? 'invert(1) brightness(1.5)' : 'none',
}))
const activeAction = ref<NodeAction | null>(null)
const responseVarDrafts = ref<Record<string, string>>({})
function handleActionChange(action: NodeAction) {
  activeAction.value = action
}
const activeActionType = computed(() => {
  return activeAction.value?.type || getActionType(props.node?.data?.action)
})
const currentActionBlueprint = computed(() => {
  if (!props.node) return null
  const nodeDef = props.catalog.find(n => n.type === nodeTypeDisplay.value)
  return getActionBlueprint(nodeDef, activeActionType.value) || null
})
const currentActionValues = computed(() => {
  const values: Record<string, ActionFieldValue> = {}
  const blueprint = currentActionBlueprint.value
  for (const f of blueprint?.fields || []) {
    if (f?.key && f.default !== undefined) {
      values[f.key] = f.default
    }
  }
  const sourceFields = activeAction.value?.fields || props.node?.data?.action?.fields || []
  for (const f of sourceFields) {
    if (f?.key && f.value !== undefined) {
      values[f.key] = f.value
    }
  }
  return values
})
const currentActionHasResponse = computed(() => {
  const blueprint = currentActionBlueprint.value
  if (!blueprint?.has_response) return false
  if (blueprint.response_visible_if) {
    return evaluateVisibleIf(blueprint.response_visible_if, currentActionValues.value)
  }
  return true
})
const currentActionResponseType = computed(() => {
  return currentActionBlueprint.value?.response_type || null
})
const responseTypeDisplay = computed(() => {
  const rt = currentActionResponseType.value
  if (!rt) return 'dynamic'
  const parts = []
  if (rt.mime) parts.push(rt.mime)
  if (rt.charset) parts.push(`charset=${rt.charset}`)
  if (rt.encoding) parts.push(`encoding=${rt.encoding}`)
  return parts.join('; ') || 'dynamic'
})
watch(() => props.node, (newNode) => {
  responseVarDrafts.value = {}
  activeAction.value = null
  if (newNode) {
    const type = newNode.data.nodeType || newNode.type || 'unknown'
    specificComponent.value = getNodeFormComponent(type)
    responseVar.value = newNode.data?.action?.response_var || ''
    const initialActionType = getActionType(newNode.data?.action)
    if (initialActionType && responseVar.value) {
      responseVarDrafts.value[initialActionType] = responseVar.value
    }
  } else {
    specificComponent.value = null
    responseVar.value = ''
  }
}, { immediate: true })
// Keep response variables scoped by action type while the dialog is open for a single node.
// Action fields are drafted in EkAutoNodeForm; this mirrors that contract for
// the response_var control rendered by this wrapper.
watch(activeAction, (newAction, oldAction) => {
  if (oldAction?.type && newAction?.type && oldAction.type !== newAction.type) {
    responseVarDrafts.value[oldAction.type] = responseVar.value
    oldAction.response_var = responseVar.value
  }

  if (!newAction?.type) {
    return
  }

  const hasDraft = Object.prototype.hasOwnProperty.call(responseVarDrafts.value, newAction.type)
  responseVar.value = hasDraft ? responseVarDrafts.value[newAction.type] : (newAction.response_var || '')
  newAction.response_var = responseVar.value
})
watch(responseVar, (val) => {
  if (activeAction.value?.type) {
    responseVarDrafts.value[activeAction.value.type] = val
    activeAction.value.response_var = val
  }
})
function onClose() {
  emit('close')
  isVisible.value = false
}
function onSave() {
  const finalAction = nodeCompRef.value?.getData?.()
  if (!finalAction || !props.node) {
    ElMessage.error("Failed to collect node configuration")
    return
  }
  // Ensure response_var is saved inside the action object
  finalAction.response_var = responseVar.value
  const nodeType = nodeTypeDisplay.value
  const nodeDef = props.catalog.find(n => n.type === nodeType)
  if (nodeDef) {
    const validation = validateNodeConfig(finalAction, nodeDef)
    if (!validation.valid) {
      ElMessage.error({
        message: `Invalid configuration:\n${validation.errors.join('\n')}`,
        duration: 5000
      })
      return
    }
  }
  emit('save', {
    id: props.node.id,
    action: finalAction,
    label: nodeLabel.value
  })
  isVisible.value = false
}
function formatVersion(version?: string) {
  if (!version) return 'unknown version'
  return String(version).startsWith('v') ? String(version) : `v${version}`
}
</script>
