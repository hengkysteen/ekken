import type { ActionFieldValue } from '../types/node'

export interface VisibilityCondition {
  field: string
  values?: ActionFieldValue[]
  min_length?: number
  max_length?: number
}

export type VisibilityRule = VisibilityCondition | VisibilityCondition[]

function getValueLength(value: ActionFieldValue): number {
  if (Array.isArray(value)) return value.length
  if (typeof value === 'string') return value.trim().length
  return 0
}

function matchesCondition(condition: VisibilityCondition, values: Record<string, ActionFieldValue>): boolean {
  if (!condition || !condition.field) return true
  const currentValue = values[condition.field]

  if (Array.isArray(condition.values) && !condition.values.includes(currentValue)) {
    return false
  }
  if (typeof condition.min_length === 'number' && getValueLength(currentValue) < condition.min_length) {
    return false
  }
  if (typeof condition.max_length === 'number' && getValueLength(currentValue) > condition.max_length) {
    return false
  }

  return true
}

export function evaluateVisibleIf(rule: VisibilityRule | undefined | null, values: Record<string, ActionFieldValue>): boolean {
  if (!rule) return true
  if (Array.isArray(rule)) {
    return rule.every((cond) => matchesCondition(cond, values))
  }
  return matchesCondition(rule, values)
}
