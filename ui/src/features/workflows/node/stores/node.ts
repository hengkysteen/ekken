import { getErrorMessage } from '@shared/utils/getErrorMessage'
import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { nodeApi, type BuiltinVariableSpec } from '../api'
import type { NodeDefinition } from '../types/node'
import { groupNodesByTags } from '../utils/groupNodesByTags'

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
    } catch (err) {
      error.value = getErrorMessage(err, 'Failed to load node catalog')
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

  const pickerGroups = computed(() => groupNodesByTags(catalog.value, catalogFilterGroup.value))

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
