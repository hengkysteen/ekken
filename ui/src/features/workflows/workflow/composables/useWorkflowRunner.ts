import { ref, shallowRef, computed, watch, onBeforeUnmount, type Ref } from 'vue'
import { ElMessage } from 'element-plus'
import { workflowApi as api, type LogEntry, type NodeActivity } from '@workflows/workflow/api'
import { useWorkflowStore } from '@workflows/workflow/stores/workflow'

export type { LogEntry }

// Legacy records have no identity. Take those from one history response
// verbatim, including legitimate identical lines. Live events use run + sequence.
export function mergeLogs(history: LogEntry[], current: LogEntry[]) {
  const legacy = history.filter(entry => !entry.seq)
  const indexed = new Map<string, LogEntry>()
  for (const entry of [...history, ...current]) {
    if (entry.seq) indexed.set(`${entry.run_id}:${entry.seq}`, entry)
  }
  return legacy.concat([...indexed.values()].sort((a, b) => a.seq! - b.seq!)).slice(-1000)
}

export function useWorkflowRunner(workflowIdRef: Ref<string>) {
  const workflowStore = useWorkflowStore()
  const isRunning = computed(() => workflowStore.getStatus(workflowIdRef.value) === 'running')
  
  // isSubmitting murni untuk mencegah klik dobel saat API request (bukan urusan SSE/validasi)
  const isSubmitting = ref(false)
  const logs = shallowRef<LogEntry[]>([])

  const activity = shallowRef<NodeActivity>()
  // The activity queue may advance before its global running status arrives.
  // Keep the latest event, but only display it for the matching active run.
  const activeNodeId = computed(() => {
    const event = activity.value
    const status = workflowStore.getRunStatus(workflowIdRef.value)
    if (!event || status?.status !== 'running' || status.run_id !== event.run_id ||
      event.seq <= (status.seq ?? 0)) return ''
    return event.active_node_id
  })

  const message = ElMessage
  let disposed = false
  let historyRequest = 0

  function clearLogs() {
    historyRequest++
    logs.value = []
  }

  async function refreshLogs() {
    const id = workflowIdRef.value
    if (!id || disposed) return
    const request = ++historyRequest
    try {
      const history = await api.getWorkflowLogs(id)
      if (request !== historyRequest || workflowIdRef.value !== id) return
      logs.value = mergeLogs(history || [], logs.value)
    } catch {
      if (request === historyRequest) message.warning('Failed to load workflow logs')
    }
  }

  function syncStatus() {
    if (!disposed && workflowIdRef.value) return workflowStore.syncStatus(workflowIdRef.value)
  }

  watch(workflowIdRef, (id, _, onCleanup) => {
    clearLogs()
    activity.value = undefined
    if (!id) return
    const unsubscribe = workflowStore.subscribeEditor({
      id,
      activity(event) {
        if (!event || event.seq > (activity.value?.seq ?? 0)) activity.value = event
      },
      refresh() {
        void syncStatus()
        void refreshLogs()
      },
      log(entry) {
        const last = logs.value.at(-1)
        if (entry.seq && last?.seq && entry.seq <= last.seq) {
          logs.value = mergeLogs(logs.value, [entry])
        } else {
          logs.value = [...logs.value.slice(-999), entry]
        }
      },
    })
    onCleanup(unsubscribe)
  }, { immediate: true, flush: 'sync' })

  async function handleRun(beforeRunCb?: () => Promise<void>) {
    if (disposed || isSubmitting.value || isRunning.value) return
    const id = workflowIdRef.value
    isSubmitting.value = true
    try {
      if (beforeRunCb) await beforeRunCb()
      if (disposed || workflowIdRef.value !== id || isRunning.value) return
      await api.runWorkflow(id)
      message.info('Workflow execution started')
    } catch (err: any) {
      message.error({
        message: '<strong>Execution Failed:</strong><br/>' + (err.message || 'Unknown error').replace(/\n/g, '<br/>'),
        dangerouslyUseHTMLString: true,
        duration: 5000
      })
    } finally {
      await syncStatus()
      isSubmitting.value = false
    }
  }

  async function handleStop() {
    if (disposed || isSubmitting.value || !isRunning.value) return
    const id = workflowIdRef.value
    isSubmitting.value = true
    try {
      const runId = workflowStore.getRunId(id)
      if (!runId) {
        message.warning('Refreshing workflow status. Please retry Stop.')
        return
      }
      await api.stopWorkflow(id, runId)
      message.info('Stop requested')
    } catch (err: any) {
      message.error(err?.message || 'Failed to stop workflow')
    } finally {
      await syncStatus()
      isSubmitting.value = false
    }
  }

  onBeforeUnmount(() => {
    disposed = true
    historyRequest++
  })

  return {
    isRunning,
    activeNodeId,
    isSubmitting,
    logs,
    clearLogs,
    refreshLogs,
    syncStatus,
    handleRun,
    handleStop
  }
}
