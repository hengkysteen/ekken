import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { workflowApi, type Workflow } from '../api'
import { useWorkflowEditorStore } from '../stores/workflowEditor'

const workflow: Workflow = {
  id: 'mapping-test',
  name: 'Mapping test',
  status: 'idle',
  created_at: 123,
  max_iterations: 5,
  nodes: [
    {
      id: '',
      type: 'start',
      label: 'Start',
      version: '1',
      action: { type: 'run', fields: [{ key: 'enabled', type: 'boolean', label: 'Enabled', value: false }] },
    },
    {
      id: 'target',
      type: 'target',
      label: 'Target',
      action: { type: 'run', fields: [] },
    },
  ],
  edges: [
    { source: 'node-0', target: 'target', sourceHandle: '' },
    { source: 'node-0', target: 'target', sourceHandle: 'failure' },
  ],
  positions: { target: { x: 42, y: 80 } },
}

describe('workflow editor mapping', () => {
  beforeEach(() => {
    localStorage.clear()
    setActivePinia(createPinia())
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('round-trips an imported workflow with legacy IDs and handles', () => {
    const editor = useWorkflowEditorStore()
    editor.edgeStyle = 'straight'
    editor.edgeAnimated = true
    editor.importWorkflowFromJson(JSON.stringify({
      ...workflow,
      nodes: [{ ...workflow.nodes[0], id: undefined }, workflow.nodes[1]],
      edges: [{ source: 'node-0', target: 'target' }, workflow.edges[1]],
    }))

    expect(editor.flowEdges[0]).toEqual({
      id: 'e-node-0-target-success',
      source: 'node-0',
      sourceHandle: 'success',
      target: 'target',
      type: 'straight',
      animated: true,
      style: { strokeWidth: 2 },
      markerEnd: { type: 'arrowclosed' },
    })
    expect(editor.buildSavePayload()).toEqual({
      ...workflow,
      nodes: [
        {
          id: 'node-0',
          type: 'start',
          label: 'Start',
          version: '1',
          action: { type: 'run', fields: [{ key: 'enabled', value: false }] },
        },
        { id: 'target', type: 'target', label: 'Target', action: { type: 'run', fields: [] } },
      ],
      edges: [{ source: 'node-0', target: 'target', sourceHandle: 'success' }, workflow.edges[1]],
      positions: { 'node-0': { x: 100, y: 200 }, target: { x: 42, y: 80 } },
    })
  })

  it('maps the same positions and edges when loading from the API', async () => {
    const editor = useWorkflowEditorStore()
    editor.importWorkflowFromJson(JSON.stringify(workflow))
    const importedPayload = editor.buildSavePayload()
    const importedEdges = editor.flowEdges
    vi.spyOn(workflowApi, 'getWorkflow').mockResolvedValue(workflow)

    await editor.loadWorkflow(workflow.id)

    expect(editor.buildSavePayload()).toEqual(importedPayload)
    expect(editor.flowEdges).toEqual(importedEdges)
  })

  it('replaces only the edge for the same source and handle', () => {
    const editor = useWorkflowEditorStore()
    editor.importWorkflowFromJson(JSON.stringify(workflow))

    editor.addEdge('node-0', null, 'replacement')

    expect(editor.flowEdges.map(edge => edge.id)).toEqual([
      'e-node-0-target-failure',
      'e-node-0-replacement-success',
    ])
  })
})
