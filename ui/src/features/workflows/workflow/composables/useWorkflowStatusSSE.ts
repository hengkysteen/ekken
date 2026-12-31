import { onScopeDispose } from 'vue'
import type { LogEntry, NodeActivity, WorkflowStatus } from '../api'

interface EditorSubscription {
  id: string
  activity: (event?: NodeActivity) => void
  log: (entry: LogEntry) => void
  refresh: () => void
}

// Pinia owns one source per tab. Change the server-side log filter when
// entering/leaving an editor, keeping global status on every page.
export function useWorkflowStatusSSE(
  update: (status: WorkflowStatus) => void,
  snapshot: (statuses: WorkflowStatus[]) => void,
) {
  let source: EventSource | undefined
  let editor: EditorSubscription | undefined
  let enabled = false
  let retry: ReturnType<typeof setTimeout> | undefined

  function close() {
    clearTimeout(retry)
    source?.close()
    source = undefined
  }

  function open() {
    close()
    if (!enabled) return
    const current = editor
    const url = new URL('/api/workflows/status', window.location.origin)
    url.searchParams.set('snapshot', '1')
    if (current) {
      url.searchParams.set('workflow_id', current.id)
      url.searchParams.set('activity', '1')
    }
    const stream = new EventSource(url.href)
    source = stream

    function listen<T>(name: string, accept: (value: T) => void) {
      stream.addEventListener(name, (event) => {
        if (stream !== source) return
        let data: T
        try {
          data = JSON.parse((event as MessageEvent).data)
        } catch {
          return
        }
        accept(data)
      })
    }
    let synced = false
    listen('status_update', update)
    listen('connector_session_invalidated', () => {
      window.dispatchEvent(new Event('connector_session_invalidated'))
    })
    listen<WorkflowStatus[]>('status_snapshot', (statuses) => {
      synced = true
      snapshot(statuses)
      current?.refresh()
    })
    if (current) {
      listen('log_entry', current.log)
      listen<NodeActivity>('node_activity', event => {
        if (synced && event.id === current.id) current.activity(event)
      })
    }
    stream.addEventListener('error', () => {
      // Native EventSource retries network drops. A proxy error may close it permanently.
      if (stream !== source) return
      synced = false
      current?.activity()
      if (stream.readyState !== EventSource.CLOSED) return
      close()
      retry = setTimeout(open, 3000)
    })
  }

  function connect() {
    if (enabled) return
    enabled = true
    open()
  }

  function disconnect() {
    enabled = false
    editor?.activity()
    close()
  }

  function subscribe(subscription: EditorSubscription) {
    editor = subscription
    open()
    return () => {
      if (editor !== subscription) return
      editor = undefined
      open()
    }
  }

  onScopeDispose(disconnect)
  return { connect, disconnect, subscribe }
}
