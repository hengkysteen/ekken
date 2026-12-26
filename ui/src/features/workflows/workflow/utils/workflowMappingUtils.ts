import { MarkerType, type Edge, type XYPosition } from '@vue-flow/core'
import type { Workflow, WorkflowEdge } from '@workflows/workflow/api'
import type { WorkflowNode } from '@workflows/node/types/node'
import { buildNodeData, serializeActionForSave } from '@workflows/node/utils/node'
import { getVueFlowType } from '@workflows/workflow/utils/vueFlowUtils'
import { useNodeStore } from '@workflows/node/stores/node'
import type { FlowNode } from '../types'

export function buildSavePayload(
  workflowId: string,
  workflowName: string,
  workflowStatus: string,
  createdAt: number,
  flowNodes: FlowNode[],
  flowEdges: Edge[],
  maxIterations?: number
): Workflow {
  const nodes: WorkflowNode[] = flowNodes.map((n) => ({
    id: n.id,
    type: n.data.nodeType || n.type || '',
    version: n.data.version || undefined,
    label: n.data.label,
    action: serializeActionForSave(n.data.action),
  }))

  const edges: WorkflowEdge[] = flowEdges.map((e) => ({
    source: e.source,
    sourceHandle: e.sourceHandle || 'success',
    target: e.target,
  }))

  const positions: Record<string, XYPosition> = {}
  for (const n of flowNodes) {
    if (n.position) positions[n.id] = { x: n.position.x, y: n.position.y }
  }

  return {
    id: workflowId,
    name: workflowName,
    status: workflowStatus,
    created_at: createdAt,
    nodes,
    edges,
    positions,
    max_iterations: maxIterations,
  }
}

export function sanitizeWorkflowPayload(workflow: Workflow): Workflow {
  return {
    ...workflow,
    nodes: (workflow.nodes || []).map(n => ({
      id: n.id,
      type: n.type,
      version: n.version || undefined,
      label: n.label,
      action: serializeActionForSave(n.action),
    })),
    edges: (workflow.edges || []).map(e => ({
      source: e.source,
      sourceHandle: e.sourceHandle || 'success',
      target: e.target,
    })),
    positions: workflow.positions,
  }
}

export function mapNodesToFlow(nodes: WorkflowNode[], positions: Record<string, XYPosition>): FlowNode[] {
  const nodeStore = useNodeStore()
  return nodes.map((n, i) => {
    // Match the runner and edge validator for legacy workflows.
    const id = n.id || `node-${i}`
    const pos = positions[id] || positions[n.id] || { x: 100 + i * 250, y: 200 }
    const def = nodeStore.findDef(n.type)
    return {
      id,
      type: getVueFlowType(n.type),
      position: { x: pos.x, y: pos.y },
      data: buildNodeData({ ...n, id }, def),
    }
  })
}

type WorkflowEdgeInput = Omit<WorkflowEdge, 'sourceHandle'> & { sourceHandle?: string | null }

export function toFlowEdge(edge: WorkflowEdgeInput, edgeStyle: string, edgeAnimated: boolean): Edge {
  const { source, target } = edge
  const sourceHandle = edge.sourceHandle || 'success'
  return {
    id: `e-${source}-${target}-${sourceHandle}`,
    source,
    sourceHandle,
    target,
    type: edgeStyle,
    animated: edgeAnimated,
    style: { strokeWidth: 2 },
    markerEnd: { type: MarkerType.ArrowClosed },
  }
}

export function mapEdgesToFlow(edges: WorkflowEdgeInput[], edgeStyle: string, edgeAnimated: boolean): Edge[] {
  return edges.map(edge => toFlowEdge(edge, edgeStyle, edgeAnimated))
}
