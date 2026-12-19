import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { nodeApi, type BuiltinVariableSpec } from '../api'
import type { NodeDefinition } from '../types/node'

export const useNodeStore = defineStore('node', () => {
  const catalog = ref<NodeDefinition[]>([])
  const variables = ref<BuiltinVariableSpec[]>([])
  const catalogFilterGroup = ref<string | null>(null)
  const isLoading = ref(false)
  const error = ref<string | null>(null)

  async function loadCatalog() {
    isLoading.value = true
    error.value = null
    try {
      const data = await nodeApi.getCatalog()
      catalog.value = data || []
    } catch (err: any) {
      error.value = err?.message || 'Failed to load node catalog'
      catalog.value = []
      throw err
    } finally {
      isLoading.value = false
    }
  }

  async function loadVariables() {
    try {
      const data = await nodeApi.getVariables()
      variables.value = data || []
    } catch {
      variables.value = []
    }
  }

  function findDef(type: string) {
    return catalog.value.find((c) => c.type === type)
  }

  const pickerGroups = computed(() => {
    const groups: Record<string, { name: string; nodes: NodeDefinition[] }> = {}

    const nodesToGroup = catalogFilterGroup.value
      ? catalog.value.filter(n => n.tags?.includes(catalogFilterGroup.value as any))
      : catalog.value

    for (const node of nodesToGroup) {
      const tags = catalogFilterGroup.value
        ? [catalogFilterGroup.value]
        : (node.tags && node.tags.length > 0)
          ? Array.from(new Set(node.tags))
          : ['Other']
      for (const g of tags) {
        if (!groups[g]) groups[g] = { name: g, nodes: [] }
        groups[g].nodes.push(node)
      }
    }
    return Object.values(groups)
  })

  return {
    catalog,
    variables,
    catalogFilterGroup,
    isLoading,
    error,
    pickerGroups,
    loadCatalog,
    loadVariables,
    findDef
  }
})
