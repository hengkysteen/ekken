import { defineStore } from 'pinia'
import { computed, ref, type Ref } from 'vue'
import { Storage, StorageKeys } from '@shared/utils/storage'
import { mapNodesToFlow, mapEdgesToFlow } from '@workflows/workflow/utils/workflowMappingUtils'
import { DEFAULT_EDGE_STYLE, DEFAULT_EDGE_ANIMATED } from '@workflows/workflow/utils/workflowSettings'

// Composables
import { useWorkflowDraft, type Viewport } from '../composables/useWorkflowDraft'
import { useWorkflowFile } from '../composables/useWorkflowFile'
import { useWorkflowActions } from '../composables/useWorkflowActions'
import { useWorkflowApi } from '../composables/useWorkflowApi'
import type { Edge } from '@vue-flow/core'
import type { Workflow } from '../api'
import type { FlowNode } from '../types'

export const useWorkflowEditorStore = defineStore('workflowEditor', () => {
  // --- Appearance Settings ---
  const edgeStyle = Storage.use<string>(StorageKeys.EDGE_STYLE, DEFAULT_EDGE_STYLE)
  const edgeAnimated = Storage.use<boolean>(StorageKeys.EDGE_ANIMATED, DEFAULT_EDGE_ANIMATED)

  // --- State ---
  const workflow: Ref<Workflow | null> = ref(null)
  const flowNodes: Ref<FlowNode[]> = ref([])
  const flowEdges: Ref<Edge[]> = ref([])
  const savedViewport = ref<Viewport>({ x: 0, y: 0, zoom: 1 })
  const isLoading = ref(true)
  const showSidebar = Storage.use<boolean>(StorageKeys.SIDEBAR_RIGHT_COLLAPSED, true)
  const mynodesTabKey = ref(0)

  // --- Initialize Composables ---
  const { getDraft } = useWorkflowDraft(
    computed(() => workflow.value?.id),
    flowNodes,
    flowEdges,
    savedViewport
  )

  const { exportWorkflowToFile: exportToFile, importWorkflowFromJson: importFromJson } = useWorkflowFile()

  const actions = useWorkflowActions(
    workflow,
    flowNodes,
    flowEdges,
    edgeStyle,
    edgeAnimated,
    isLoading,
    savedViewport
  )

  const apiActions = useWorkflowApi(
    workflow,
    flowNodes,
    flowEdges,
    savedViewport,
    isLoading,
    edgeStyle,
    edgeAnimated,
    getDraft
  )

  // --- Store Local Actions (Mappings) ---
  function importWorkflow(imported: Workflow) {
    const nodes = imported.nodes || []
    const edges = imported.edges || []
    const positions = imported.positions || {}
    workflow.value = {
      ...imported,
      nodes,
      edges,
      positions,
    }

    flowNodes.value = mapNodesToFlow(nodes, positions)
    flowEdges.value = mapEdgesToFlow(edges, edgeStyle.value, edgeAnimated.value)
  }

  function exportWorkflowToFile(filename: string) {
    const payload = apiActions.buildSavePayload()
    if (payload) exportToFile(payload, filename)
  }

  function importWorkflowFromJson(jsonString: string) {
    const imported = importFromJson(jsonString)
    importWorkflow(imported)
    return imported
  }

  return {
    // State
    edgeStyle, edgeAnimated, workflow, flowNodes, flowEdges, savedViewport, isLoading, showSidebar, mynodesTabKey,

    // Actions from Composables
    ...actions,
    ...apiActions,

    // Overrides/Mappings
    exportWorkflowToFile,
    importWorkflowFromJson,
  }
})
