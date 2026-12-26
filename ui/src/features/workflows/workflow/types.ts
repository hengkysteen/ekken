import type { Node } from '@vue-flow/core'
import type { FlowNodeData } from '@workflows/node/types/node'

export type FlowNode = Node<FlowNodeData> & { data: FlowNodeData }
