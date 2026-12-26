import type { Ref } from 'vue'
import { watchDebounced } from '@vueuse/core'
import { type Edge, type XYPosition } from '@vue-flow/core'
import { Storage, StorageKeys } from '@shared/utils/storage'

import type { FlowNode } from '../types'

export interface Viewport {
  x: number
  y: number
  zoom: number
}

export interface CanvasDraft {
  positions?: Record<string, XYPosition>
  viewport?: Viewport
}

export function useWorkflowDraft(
  workflowId: Ref<string | undefined>,
  flowNodes: Ref<FlowNode[]>,
  flowEdges: Ref<Edge[]>,
  savedViewport: Ref<Viewport>
) {
  // Load draft from storage
  function getDraft(): CanvasDraft | null {
    const id = workflowId.value
    return id ? Storage.get<CanvasDraft>(StorageKeys.CANVAS_DRAFT(id)) : null
  }

  // Save current state to draft
  function saveDraft() {
    const id = workflowId.value
    if (!id) return

    const positions: Record<string, XYPosition> = {}
    for (const n of flowNodes.value) {
      if (n.position) {
        positions[n.id] = { x: n.position.x, y: n.position.y }
      }
    }

    const key = StorageKeys.CANVAS_DRAFT(id)
    const existing = Storage.get<CanvasDraft>(key) || {}
    
    Storage.set(key, {
      ...existing,
      positions,
      viewport: savedViewport.value
    })
  }

  // Automatic sync on changes - Debounced to avoid lag during interactions (like selecting nodes)
  watchDebounced([flowNodes, flowEdges, savedViewport], () => {
    saveDraft()
  }, { deep: true, debounce: 1000, maxWait: 3000 })

  return {
    getDraft,
    saveDraft
  }
}
