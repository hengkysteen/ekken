import { defineStore } from 'pinia'
import { ref, shallowReactive } from 'vue'
import { workflowApi as api } from '@workflows/workflow/api'
import type { Workflow, WorkflowStatus } from '@workflows/workflow/api'
import { Storage } from '@shared/utils/storage'
import { useWorkflowStatusSSE } from '@workflows/workflow/composables/useWorkflowStatusSSE'
import { ElNotification } from 'element-plus'
import { truncate } from '@/shared/utils/string'

export const useWorkflowStore = defineStore('workflow', () => {
  // --- State ---
  const workflows = ref<Workflow[]>([])
  const statuses = ref<Record<string, string>>({})
  const loading = ref(false)
  const initialized = ref(false)
  const latest = shallowReactive(new Map<string, WorkflowStatus>())
  let generation = 0

  function applyStatus(event: WorkflowStatus, notify = false) {
    const { id, status, name } = event
    const previous = latest.get(id)
    if (previous?.seq && (event.seq ?? 0) <= previous.seq) return
    latest.set(id, event)
    statuses.value[id] = status
    if (notify && ['done', 'error', 'stopped'].includes(status)) {
      ElNotification({
        title: `Workflow ${status}`,
        message: `"${truncate(name || id, 30)}" ${status}`,
        type: status === 'done' ? 'success' : status === 'error' ? 'error' : 'info',
        position: 'top-right',
        showClose: true,
        duration: 6000,
      })
    }
  }

  async function syncStatus(id: string) {
    const requestGeneration = generation
    const previous = latest.get(id)
    try {
      const result = await api.getWorkflowStatus(id)
      if (requestGeneration !== generation || result.id !== id) return
      if (!result.seq && previous !== latest.get(id)) return
      applyStatus(result)
    } catch (error) {
      console.warn('Failed to refresh workflow status', error)
    }
  }

  function reconcile(snapshot: WorkflowStatus[]) {
    generation++
    const seen = new Set<string>()
    for (const status of snapshot) {
      seen.add(status.id)
      applyStatus(status)
    }
    // A restarted backend may only have persisted status for a previous run.
    for (const [id, status] of Object.entries(statuses.value)) {
      if (seen.has(id)) continue
      latest.delete(id)
      if (status === 'running') void syncStatus(id)
    }
  }

  const sse = useWorkflowStatusSSE(event => applyStatus(event, true), reconcile)

  function disconnectSSE() {
    generation++
    sse.disconnect()
  }

  function getStatus(id: string) {
    return statuses.value[id] || 'idle'
  }

  function getStatusSeverity(id: string) {
    const status = getStatus(id)
    const severityMap: Record<string, string> = {
      idle: 'secondary',
      running: 'success',
      error: 'danger',
    }
    return severityMap[status] || 'secondary'
  }

  // --- CRUD Actions ---

  async function fetchWorkflows() {
    loading.value = true
    try {
      const data = await api.getWorkflows()
      workflows.value = data || []

      // Sync initial statuses from backend
      for (const wf of workflows.value) {
        const backendStatus = wf.status || 'idle'
        if (statuses.value[wf.id] === undefined) {
          statuses.value[wf.id] = backendStatus
          if (backendStatus === 'running') void syncStatus(wf.id)
        }
      }
    } catch (err) {
      console.error('Failed to load workflows:', err)
    } finally {
      loading.value = false
      initialized.value = true
    }
  }

  async function createWorkflow(name: string) {
    const wf: Partial<Workflow> = {
      name: name.trim(),
      nodes: [],
    }
    const response = await api.createWorkflow(wf)
    await fetchWorkflows()
    return response.id
  }

  async function deleteWorkflow(id: string) {
    await api.deleteWorkflow(id)
    Storage.clearWorkflowData(id)
    latest.delete(id)
    delete statuses.value[id]
    await fetchWorkflows()
  }

  async function deleteAllWorkflows() {
    const deletedIds = workflows.value.map((wf) => wf.id)

    await api.deleteAllWorkflows()

    for (const id of deletedIds) {
      Storage.clearWorkflowData(id)
    }
    workflows.value = []
    statuses.value = {}
    latest.clear()
    initialized.value = true
  }

  return {
    // State
    workflows,
    statuses,
    loading,
    initialized,

    // SSE
    connectSSE: sse.connect,
    subscribeEditor: sse.subscribe,
    getRunId: (id: string) => latest.get(id)?.run_id,
    getRunStatus: (id: string) => latest.get(id),
    syncStatus,
    disconnectSSE,

    // Getters/Helpers
    getStatus,
    getStatusSeverity,

    // CRUD
    fetchWorkflows,
    createWorkflow,
    deleteWorkflow,
    deleteAllWorkflows,

  }
})
