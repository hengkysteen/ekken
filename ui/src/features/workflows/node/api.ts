import { request } from '@shared/api/request'
import type { NodeDefinition } from '@workflows/node/types/node'

export interface BuiltinVariableExample {
  syntax: string
  description: string
  example: string
}

export interface BuiltinVariableSpec {
  name: string
  label: string
  syntax: string
  description: string
  notes?: string[]
  examples?: BuiltinVariableExample[]
}

export const nodeApi = {
  getCatalog: () => request<NodeDefinition[]>('/nodes/catalog'),
  getVariables: () => request<BuiltinVariableSpec[]>('/nodes/variables'),
}

