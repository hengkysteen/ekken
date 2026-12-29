import { request, del, postJson, putJson } from '@shared/api/request'
import type { WorkflowNode } from '@workflows/node/types/node'

export interface WorkflowEdge {
  source: string
  sourceHandle: string
  target: string
}

export interface Workflow {
  id: string
  name: string
  status: string
  created_at: number
  updated_at?: string
  nodes: WorkflowNode[]
  edges: WorkflowEdge[]
  positions?: Record<string, { x: number; y: number }>
  trigger?: unknown
  last_run_at?: string
  max_iterations?: number
}

export interface LogMedia {
  kind: 'image' | 'video' | 'audio' | 'pdf' | 'csv'
  mime: string
  url: string
  name?: string
  path?: string
}

export interface NodeActivity {
  id: string
  run_id: string
  seq: number
  active_node_id: string
}

export interface WorkflowStatus {
  id: string
  status: string
  name?: string
  run_id?: string
  seq?: number
}

export interface LogEntry {
  run_id?: string
  seq?: number
  time: string
  level: string
  message: string
  raw?: string
  media?: LogMedia
}

export const workflowApi = {
  // Workflows
  getWorkflows: () => request<Workflow[]>('/workflows'),
  getWorkflowsStatus: () => request<Array<{ id: string, name: string, status: string }>>('/workflows/status'),
  getWorkflow: (id: string, signal?: AbortSignal) => request<Workflow>(`/workflows/${id}`, { signal }),
  createWorkflow: (wf: Partial<Workflow>) =>
    postJson<Workflow>('/workflows', wf),
  updateWorkflow: (id: string, wf: Partial<Workflow>) =>
    putJson<Workflow>(`/workflows/${id}`, wf),
  deleteWorkflow: (id: string) =>
    del<void>(`/workflows/${id}`),
  deleteAllWorkflows: () =>
    del<void>('/workflows'),
  runWorkflow: (id: string) =>
    request<void>(`/workflows/${id}/run`, { method: 'POST' }),
  stopWorkflow: (id: string, runId?: string) =>
    request<void>(`/workflows/${id}/stop${runId ? `?run_id=${encodeURIComponent(runId)}` : ''}`, { method: 'POST' }),
  getWorkflowStatus: (id: string) => request<WorkflowStatus>(`/workflows/${id}/status`),
  getWorkflowLogs: (id: string) => request<LogEntry[]>(`/workflows/${id}/logs`),
  deleteWorkflowLogs: (id: string) => del<void>(`/workflows/${id}/logs`),
}
