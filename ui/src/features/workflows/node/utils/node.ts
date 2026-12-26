import type { ActionFieldValue, FlowNodeData, NodeAction, NodeActionDefinition, NodeDefinition, NodeField, WorkflowNode } from '../types/node'




export function generateNodeId(): string {
  const chars = 'abcdefghijklmnopqrstuvwxyz0123456789'
  const arr = new Uint8Array(5)
  crypto.getRandomValues(arr)
  return Array.from(arr, b => chars[b % chars.length]).join('')
}





export function getActionType(action?: Pick<NodeAction, 'type'> | null): string {
  return action?.type || ''
}

export function getActionBlueprint(def?: NodeDefinition, actionType?: string): NodeActionDefinition | undefined {
  if (!def) return undefined
  const selectedActionType = actionType || def.default_action || def.actions?.[0]?.type
  return def.actions?.find(a => a.type === selectedActionType) || def.actions?.[0]
}

export function fieldsToValueMap(fields?: Array<Partial<NodeField>>): Record<string, ActionFieldValue> {
  const result: Record<string, ActionFieldValue> = {}
  for (const field of fields || []) {
    if (!field?.key) continue
    result[field.key] = field.value
  }
  return result
}

export function getActionValue(action: NodeAction, key: string, fallback?: ActionFieldValue): ActionFieldValue {
  const field = action?.fields?.find(f => f.key === key)
  if (field && field.value !== undefined) return field.value
  if (field && field.default !== undefined) return field.default
  return fallback
}

export function hydrateFieldsForForm(
  blueprintFields?: NodeField[],
  instanceFields?: Array<Partial<NodeField>>
): NodeField[] {
  const values = fieldsToValueMap(instanceFields)
  return (blueprintFields || []).map(field => ({
    ...field,
    value: values[field.key] !== undefined
      ? values[field.key]
      : field.default !== undefined ? field.default : undefined
  }))
}

export function hydrateActionForForm(action: NodeAction | null | undefined, def?: NodeDefinition, actionType?: string): NodeAction | NodeActionDefinition {
  const selectedActionType = actionType || getActionType(action)
  const blueprint = getActionBlueprint(def, selectedActionType)
  if (!blueprint) return action || { type: selectedActionType || '', fields: [] }

  return {
    ...blueprint,
    type: blueprint.type,
    response_var: action?.response_var || blueprint.response_var,
    fields: hydrateFieldsForForm(blueprint.fields, action?.fields)
  }
}

export function serializeActionForSave(action?: NodeAction | null): NodeAction {
  if (!action) return { type: '', fields: [] }

  const result: NodeAction = {
    type: getActionType(action),
    fields: (action.fields || [])
      .filter(field => field?.key)
      .map(field => ({ key: field.key, value: field.value }))
  }

  if (action.response_var) {
    result.response_var = action.response_var
  }

  return result
}

/**
 * Builds a minimal NodeAction instance based on a node definition and selected action type.
 */
export function buildActionInstance(def?: NodeDefinition, actionType?: string): NodeAction {
  if (!def) return { type: '', fields: [] }

  const actionDef = getActionBlueprint(def, actionType)
  const selectedActionType = actionDef?.type || actionType || def.default_action || ''

  if (!actionDef) return { type: selectedActionType, fields: [] }

  const action: NodeAction = {
    type: selectedActionType,
    fields: (actionDef.fields || []).map(f => ({
      key: f.key,
      value: f.default !== undefined ? f.default : undefined
    }))
  }

  if (actionDef.has_response) {
    action.response_var = `${def.type}.${selectedActionType}_${generateNodeId()}`
  }

  return action
}

export function calculateNodeOutputHandles(_type: string, _action: NodeAction | undefined, def?: NodeDefinition): string[] {
  return def?.output_handles || []
}

export function buildNodeData(
  node: Pick<WorkflowNode, 'id' | 'type'> & Partial<WorkflowNode> & { _label?: string; _tags?: string[]; _icon?: string },
  def?: NodeDefinition
): FlowNodeData {
  // Ensure we have an action object
  let action = node.action
  if (!action && def) {
    action = buildActionInstance(def)
  } else if (action) {
    action = serializeActionForSave(action)
  }

  const outputHandles = calculateNodeOutputHandles(node.type, action, def)
  const actionBlueprint = getActionBlueprint(def, getActionType(action))
  const storedVersion = node.version
  const installedVersion = def?.version
  const version = storedVersion || installedVersion || ''
  const needsReview = !!storedVersion && !!installedVersion && storedVersion !== installedVersion

  return {
    label: node._label || def?.label || node.label || node.type,
    nodeType: node.type,
    version,
    installedVersion,
    needsReview,
    platforms: def?.platforms || node.platforms || [],
    description: def?.description || node.description || '',
    tags: node._tags || def?.tags || node.tags || [],
    icon: node._icon || def?.icon || node.icon || '',
    action: action,
    output_handles: outputHandles,
    hide_input_handles: def?.hide_input_handles || false,
    action_has_response: actionBlueprint?.has_response ?? false,
    id: node.id,
    name: node.name,
    sourceType: node.sourceType,
  }
}
