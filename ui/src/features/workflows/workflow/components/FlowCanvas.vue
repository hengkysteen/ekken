<template>
  <div ref="canvasContainerRef" class="flow-canvas" @dragover="onDragOver" @drop="onDrop">
    <VueFlow v-model:nodes="editor.flowNodes" v-model:edges="editor.flowEdges" :min-zoom="0.1" :max-zoom="3"
      :nodes-connectable="true" :connect-on-click="true" :default-edge-type="currentEdgeType" :selection-key="null"
      :multi-selection-key="null" :delete-key="null" :multi-selection-active="false" @nodes-change="onNodesChange"
      @edges-change="onEdgesChange" @connect="onConnect" @pane-click="onPaneClick">

      <template #node-customNode="nodeProps">
        <NodeCardRaw :id="nodeProps.id" :data="nodeProps.data" :selected="selectedNodeId === nodeProps.id"
          :outgoing-handles="edgeHandles.outgoing.get(nodeProps.id)"
          :has-incoming-edge="edgeHandles.incoming.has(nodeProps.id)"
          :running="props.activeNodeId === nodeProps.id"
          :index="editor.flowNodes.findIndex(n => n.id === nodeProps.id)" @node-click="onNodeClick"
          @configure="onConfigureNode" @delete="onDeleteNode" @duplicate="onDuplicateNode"
          @add-node="onAddNodeFromHandle" @save-to-mynodes="onSaveToMyNodes" />
      </template>

      <template #edge-ekkenEdge="edgeProps">
        <EkkenEdgeRaw v-bind="edgeProps" />
      </template>

      <Background :pattern-color="gridColor" :gap="20" />
      <FlowToolbar />
    </VueFlow>

    <!-- Overlay & Modals -->
    <TriggerOverlay v-if="!editor.isLoading && editor.flowNodes.length === 0" @add-trigger="addFirstTrigger" />

    <BaseNodeForm v-model:visible="showConfigModal" :node="selectedNodeData" :catalog="nodeStore.catalog"
      :workflow-id="props.workflowId" @save="onConfigSave" @after-leave="selectedNodeData = null" />

    <NodePicker :show="showNodePicker" :catalog-groups="nodeStore.pickerGroups" :mynodes-items="mynodeStore.items"
      @pick-node="onPickNode" @after-leave="onPickerAfterLeave" @update:show="onPickerVisibilityChange" />

    <SaveToMyNodesDialog v-model="showSaveToMyNodesModal" :node-data="pendingSaveToMyNodes"
      @closed="pendingSaveToMyNodes = null" @saved="onSavedToMyNodes" />

  </div>
</template>

<script setup lang="ts">
import { computed, ref, onMounted, markRaw } from 'vue'
import { VueFlow, useVueFlow, type Connection, type EdgeChange, type NodeChange } from '@vue-flow/core'
import { Background } from '@vue-flow/background'
import { useTheme } from '@shared/composables/useTheme'
import FlowToolbar from './FlowToolbar.vue'
import SaveToMyNodesDialog from './SaveToMyNodesDialog.vue'
import { useFlowViewport } from '../composables/useFlowViewport'
import { useCanvasNodePicker } from '../composables/useCanvasNodePicker'
import { useEdgeSettings } from '../composables/useEdgeSettings'
import type { AddNodeParams } from '../composables/useWorkflowActions'
import type { NodeAction } from '@workflows/node/types/node'
import type { FlowNodeData } from '@workflows/node/types/node'
import NodeCard from '@workflows/node/components/NodeCard.vue'
import { ElMessage } from 'element-plus'

import '@vue-flow/core/dist/style.css'
import '@vue-flow/core/dist/theme-default.css'

import TriggerOverlay from '@workflows/workflow/components/TriggerOverlay.vue'
import NodePicker from '@workflows/node/components/NodePicker.vue'
import BaseNodeForm from '@workflows/node/components/BaseNodeForm.vue'
import EkkenEdge from '@workflows/workflow/components/EkkenEdge.vue'
import { useWorkflowEditorStore } from '@workflows/workflow/stores/workflowEditor'
import { useMyNodeStore } from '@workflows/mynode/stores/mynode'
import { useNodeStore } from '@workflows/node/stores/node'

// Mark NodeCard and EkkenEdge as raw to avoid reactive overhead on component definitions
const NodeCardRaw = markRaw(NodeCard)
const EkkenEdgeRaw = markRaw(EkkenEdge)

const props = defineProps<{
  workflowId: string
  activeNodeId?: string
}>()

const emit = defineEmits<{
  (e: 'canvas-ready', data: Record<string, never>): void
}>()

const editor = useWorkflowEditorStore()
const mynodeStore = useMyNodeStore()
const nodeStore = useNodeStore()
const edgeHandles = computed(() => {
  const outgoing = new Map<string, Set<string>>()
  const incoming = new Set<string>()
  for (const edge of editor.flowEdges) {
    let handles = outgoing.get(edge.source)
    if (!handles) {
      handles = new Set()
      outgoing.set(edge.source, handles)
    }
    handles.add(edge.sourceHandle || 'success')
    incoming.add(edge.target)
  }
  return { outgoing, incoming }
})
const { isDarkMode: isDark } = useTheme()
const flow = useVueFlow()
const canvasContainerRef = ref<HTMLElement | null>(null)
const { viewportCenter, getDropPosition } = useFlowViewport(flow, editor, canvasContainerRef)
const currentEdgeType = useEdgeSettings(editor)
const selectedNodeId = ref<string | null>(null)
const showConfigModal = ref(false)
const selectedNodeData = ref<{ id: string; data: FlowNodeData } | null>(null)
const showSaveToMyNodesModal = ref(false)
const pendingSaveToMyNodes = ref<FlowNodeData | null>(null)

const {
  showNodePicker, onAddNodeFromHandle, addFirstTrigger, onPickNode, onPickerVisibilityChange, onPickerAfterLeave,
} = useCanvasNodePicker((node, source) => {
  if (source) {
    editor.addNodeFromHandle(source.id, source.handleType, node)
  } else {
    editor.addNode({ ...node, position: viewportCenter.value })
  }
})

const gridColor = computed(() => isDark.value ? 'rgba(255, 255, 255, 0.4)' : 'rgba(0, 0, 0, 0.4)')

function onNodesChange(changes: NodeChange[]) {
  // Enforce single selection: if any node is being selected, deselect all others in the changes array
  const selectionChange = changes.find(c => c.type === 'select' && c.selected)
  if (selectionChange?.type === 'select') {
    changes.forEach(c => {
      if (c.type === 'select' && c.id !== selectionChange.id) {
        c.selected = false
      }
    })
  }
  editor.flowNodes = flow.applyNodeChanges(changes)
}

function onEdgesChange(changes: EdgeChange[]) {
  editor.flowEdges = flow.applyEdgeChanges(changes)
}

function onConnect(connection: Connection) {
  if (!connection.source || !connection.target) return
  editor.addEdge(connection.source, connection.sourceHandle ?? null, connection.target)
}

function onNodeClick({ node }: { node: FlowNodeData }) {
  selectedNodeId.value = node.id
}

function onPaneClick() {
  selectedNodeId.value = null
}

function onConfigureNode(nodeData: FlowNodeData) {
  selectedNodeId.value = nodeData.id
  selectedNodeData.value = { id: nodeData.id, data: { ...nodeData } }
  showConfigModal.value = true
}

function onConfigSave({ id, action, label }: { id: string; action: NodeAction; label: string }) {
  editor.updateNodeAction(id, { action, label })
}

function onDeleteNode({ id }: { id: string }) {
  editor.removeNode(id)
  ElMessage.success('Node deleted')
}

function onDuplicateNode({ id }: { id: string }) {
  editor.duplicateNode(id)
  ElMessage.success('Node duplicated')
}

function onSaveToMyNodes({ data }: { data: FlowNodeData }) {
  pendingSaveToMyNodes.value = data
  showSaveToMyNodesModal.value = true
}

function onSavedToMyNodes() {
  editor.showSidebar = true
  editor.mynodesTabKey++
}

function onDragOver(event: DragEvent) {
  event.preventDefault()
  if (event.dataTransfer) event.dataTransfer.dropEffect = 'move'
}

function onDrop(event: DragEvent) {
  event.preventDefault()
  event.stopPropagation()
  const nodeData = event.dataTransfer?.getData('application/vueflow')
  if (!nodeData) return
  let node: AddNodeParams
  try {
    node = JSON.parse(nodeData)
  } catch {
    return
  }
  if (!node || typeof node.type !== 'string') return
  const isFromMyNodes = node.sourceType === 'mynodes'
  if (editor.flowNodes.length === 0 && !node.tags?.includes('Trigger')) {
    ElMessage.warning('Please add a Trigger node first to start your workflow.')
    return
  }

  editor.addNode({ ...node, position: getDropPosition(), sourceType: isFromMyNodes ? 'mynodes' : 'catalog' })
}

onMounted(() => {
  emit('canvas-ready', {})
})

defineExpose({ viewportCenter })
</script>

<style scoped>
.flow-canvas {
  flex: 1;
  height: 100%;
  position: relative;
  background-color: var(--el-bg-color);
}

.flow-canvas :deep(.vue-flow__node) {
  cursor: default;
}

.flow-canvas :deep(.vue-flow__edge.selected .vue-flow__edge-path) {
  stroke: var(--el-color-primary) !important;
  stroke-width: 3 !important;
}

.flow-canvas :deep(.vue-flow__edge-path) {
  stroke-width: 2;
  transition: stroke 0.2s ease, stroke-width 0.2s ease;
  stroke: var(--el-border-color-dark);
}
</style>
