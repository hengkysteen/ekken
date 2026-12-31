<template>
  <div class="node-card-wrapper" :class="{ selected: isSelected }" @contextmenu.prevent.stop="onContextMenu">
    <NodeContextMenu v-model:show="showMenu" :x="menuX" :y="menuY" :node-type="data.nodeType" :index="props.index"
      @select="handleMenuSelect" />
    <!-- "MY NODE" Badge -->
    <div v-if="data.sourceType === 'mynodes'" class="mynodes-badge" :title="data.name || 'MY NODE'">
      {{ data.name || 'MY NODE' }}
    </div>
    <!-- Input Handle -->
    <Handle v-if="showInput" id="input" type="target" :position="Position.Left" class="handle-input" />
    <div class="node-card" @click="handleClick">
      <div v-if="unavailable || needsReview" class="version-review-badge">
        {{ unavailable ? 'Unavailable' : 'Version mismatch' }}
      </div>
      <div class="node-header">
        <div class="icon-wrapper">
          <el-image v-if="data.icon" :src="data.icon" class="node-icon" fit="contain" :style="iconStyle" />
          <el-icon v-else class="node-icon-placeholder">
            <Grid />
          </el-icon>
        </div>
        <div class="node-label" :title="data.label">{{ data.label }}</div>
        <div v-if="data.tags?.length" class="node-tag">{{ data.tags[0] }}</div>
      </div>
      <div class="node-body">
        <div class="action-section">
          <span class="action-name">{{ data.action?.type || data.nodeType }}</span>
        </div>
      </div>
    </div>
    <svg v-if="running" class="node-activity" viewBox="0 0 180 140" role="img" aria-label="Running">
      <rect x="0" y="0" width="180" height="140" rx="12" stroke-opacity=".28" />
      <rect class="node-activity-trace" x="0" y="0" width="180" height="140" rx="12" pathLength="100" />
    </svg>
    <!-- Output Handles -->
    <NodeOutputHandles :handles="outputHandles" :neutral="useFallbackHandle" @add-node="onAddNode" />
  </div>
</template>
<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { Handle, Position, useVueFlow } from '@vue-flow/core'
import { Grid } from '@element-plus/icons-vue'
import { useTheme } from '@shared/composables/useTheme'
import type { FlowNodeData } from '../types/node'
import { useNodeStore } from '../stores/node'
import NodeOutputHandles from './NodeOutputHandles.vue'
import NodeContextMenu from './NodeContextMenu.vue'
const props = defineProps<{
  id: string
  data: FlowNodeData
  selected?: boolean
  running?: boolean
  index?: number
  outgoingHandles?: ReadonlySet<string>
  hasIncomingEdge?: boolean
}>()
const emit = defineEmits<{
  (e: 'node-click', data: { node: FlowNodeData; originalEvent?: MouseEvent }): void
  (e: 'configure', data: FlowNodeData): void
  (e: 'delete', data: { id: string }): void
  (e: 'duplicate', data: { id: string }): void
  (e: 'add-node', data: { id: string; handleType: string }): void
  (e: 'save-to-mynodes', data: { id: string; data: FlowNodeData }): void
}>()
const showMenu = ref(false)
const menuX = ref(0)
const menuY = ref(0)
const isSelected = computed(() => props.selected)
const nodeStore = useNodeStore()
const { updateNodeInternals } = useVueFlow()
const definition = computed(() => nodeStore.findDef(props.data.nodeType))
const unavailable = computed(() => {
  const action = props.data.action?.type
  return !definition.value || (!!action && !definition.value.actions?.some(item => item.type === action))
})
const needsReview = computed(() => {
  const installedVersion = definition.value?.version
  return !!installedVersion && !!props.data.version && installedVersion !== props.data.version
})
const showInput = computed(() => props.hasIncomingEdge || !definition.value?.hide_input_handles)
const knownHandles = computed(() => [...new Set([
  ...(definition.value?.output_handles ?? []),
  ...(props.outgoingHandles ?? []),
])])
const useFallbackHandle = computed(() => knownHandles.value.length === 0 && (unavailable.value || needsReview.value))
const outputHandles = computed(() => useFallbackHandle.value ? ['success'] : knownHandles.value)
watch([showInput, () => JSON.stringify(outputHandles.value)], () => updateNodeInternals([props.id]), { flush: 'post' })
// Close menu when node is deselected
watch(isSelected, (selected) => {
  if (!selected) {
    showMenu.value = false
  }
})
const { isDarkMode: isDark } = useTheme()
const iconStyle = computed(() => ({
  filter: isDark.value ? 'invert(1) brightness(1.5)' : 'none'
}))
const handleClick = (e: MouseEvent) => {
  emit('node-click', { node: { ...props.data, id: props.id }, originalEvent: e })
}
const handleMenuSelect = (key: string) => {
  if (key === 'configure') {
    emit('configure', { ...props.data, id: props.id })
  } else if (key === 'delete') {
    emit('delete', { id: props.id })
  } else if (key === 'duplicate') {
    emit('duplicate', { id: props.id })
  } else if (key === 'save_to_mynodes') {
    emit('save-to-mynodes', { id: props.id, data: props.data })
  }
}
function onContextMenu(e: MouseEvent) {
  menuX.value = e.clientX
  menuY.value = e.clientY
  showMenu.value = true
  emit('node-click', { node: { ...props.data, id: props.id }, originalEvent: e })
}
const onAddNode = (handleType: string) => emit('add-node', { id: props.id, handleType })
</script>
<style scoped>
.node-card-wrapper {
  position: relative;
  width: 180px;
  height: 140px;
}

.node-activity {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  overflow: visible;
  pointer-events: none;
  z-index: 4;
  fill: none;
  stroke: #2684ff;
  stroke-width: 3;
}

.node-activity-trace {
  stroke-linecap: round;
  stroke-dasharray: 24 76;
  animation: node-orbit 1.65s linear infinite;
}

@keyframes node-orbit {
  to { stroke-dashoffset: -100; }
}

@media (prefers-reduced-motion: reduce) {
  .node-activity-trace {
    animation: none;
    stroke-dasharray: none;
  }
}

.node-card {
  position: relative;
  background-color: var(--el-bg-color-overlay);
  border: 1px solid var(--el-border-color-dark);
  border-radius: 12px;
  overflow: hidden;
  box-shadow: var(--el-box-shadow-lighter);
  transition: border-color 0.2s, box-shadow 0.2s;
  cursor: pointer;
  user-select: none;
  width: 180px;
  height: 140px;
  display: flex;
  flex-direction: column;
}

.node-card-wrapper.selected .node-card {
  border-color: var(--el-color-primary);
  box-shadow: 0 0 0 2px var(--el-color-primary-light-8), var(--el-box-shadow-light);
}

.node-header {
  position: relative;
  padding: 6px 12px 12px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
  text-align: center;
  background-color: var(--el-fill-color-light);
  border-bottom: 1px solid var(--el-border-color-lighter);
  flex-shrink: 0;
  height: 70px;
  box-sizing: border-box;
}

.icon-wrapper {
  width: 26px;
  height: 26px;
  background-color: var(--el-bg-color);
  border-radius: 7px;
  display: flex;
  align-items: center;
  justify-content: center;
  box-shadow: inset 0 0 0 1px var(--el-border-color-lighter);
  flex-shrink: 0;
}

.node-icon {
  width: 16px;
  height: 16px;
}

.node-icon-placeholder {
  font-size: 14px;
  color: var(--el-text-color-placeholder);
}

.node-label {
  font-size: 13px;
  font-weight: 700;
  color: var(--el-text-color-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  line-height: 1.2;
  width: 100%;
  text-align: center;
}

.node-tag {
  position: absolute;
  left: 50%;
  bottom: 0;
  transform: translate(-50%, 50%);
  z-index: 2;
  font-size: 9px;
  color: var(--el-text-color-secondary);
  background-color: var(--el-bg-color-overlay);
  border: 1px solid var(--el-border-color-lighter);
  padding: 1px 7px;
  border-radius: 999px;
  text-transform: uppercase;
  letter-spacing: 0.5px;
  font-weight: 600;
  line-height: 1.3;
  white-space: nowrap;
}

.node-body {
  padding: 0 12px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  flex: 1;
  box-sizing: border-box;
}

.action-section {
  display: flex;
  align-items: center;
  justify-content: center;
  max-width: 100%;
}

.action-name {
  font-size: 11px;
  color: var(--el-color-primary);
  background-color: var(--el-color-primary-light-9);
  padding: 2px 8px;
  border-radius: 4px;
  font-weight: 600;
  text-transform: uppercase;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* Handles Styling */
.handle-input {
  width: 14px;
  height: 14px;
  background: var(--el-color-primary);
  border: 3px solid var(--el-bg-color-overlay);
  box-shadow: 0 0 0 1px var(--el-border-color-light);
  left: -7px;
  top: 50%;
  transform: translateY(-50%);
  z-index: 100;
}

.mynodes-badge {
  position: absolute;
  top: -10px;
  left: 50%;
  transform: translateX(-50%);
  z-index: 10;
  background-color: var(--el-color-primary);
  color: white;
  border: 2px solid var(--el-bg-color-overlay);
  box-shadow: var(--el-box-shadow-lighter);
  font-size: 9px;
  font-weight: 700;
  letter-spacing: 0.3px;
  padding: 1px 10px;
  border-radius: 999px;
  max-width: 164px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  pointer-events: none;
}

.version-review-badge {
  position: absolute;
  left: 0;
  z-index: 3;
  background: var(--el-color-warning);
  color: white;
  font-size: 9px;
  font-weight: 900;
  padding: 2px 6px;
  border-radius: 0 0 10px 0;
}
</style>
