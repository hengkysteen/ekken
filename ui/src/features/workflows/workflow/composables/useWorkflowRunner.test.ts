import { createApp, isVNode, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { createPinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { useWorkflowRunner } from './useWorkflowRunner'
import { useWorkflowStore } from '../stores/workflow'
import { useWorkflowEditorStore } from '../stores/workflowEditor'
import { workflowApi as api, type LogEntry } from '../api'

vi.mock('@workflows/workflow/api', () => ({
  workflowApi: {
    getWorkflowStatus: vi.fn(async (id: string) => ({ id, status: 'idle' })),
    getWorkflowLogs: vi.fn(async () => []),
    updateWorkflow: vi.fn(),
    runWorkflow: vi.fn(),
    stopWorkflow: vi.fn(),
  },
}))
vi.mock('element-plus', () => ({ ElNotification: vi.fn(), ElMessage: { info: vi.fn(), error: vi.fn() } }))

class TestSource extends EventTarget {
  static readonly CLOSED = 2
  static instances: TestSource[] = []
  readyState = 1
  url: string
  constructor(url: string) {
    super()
    this.url = url
    TestSource.instances.push(this)
  }
  send(type: string, data: unknown) {
    this.dispatchEvent(new MessageEvent(type, { data: JSON.stringify(data) }))
  }
  close() { this.readyState = TestSource.CLOSED }
}

function live() {
  return TestSource.instances.filter(source => source.readyState !== TestSource.CLOSED)
}

function tab() {
  const pinia = createPinia()
  const store = useWorkflowStore(pinia)
  const id = ref('a')
  let runner!: ReturnType<typeof useWorkflowRunner>
  const app = createApp({
    setup() {
      runner = useWorkflowRunner(id)
      return () => null
    },
  })
  app.use(pinia)
  app.mount(document.createElement('div'))
  store.connectSSE()
  return { id, pinia, store, app, runner, source: live().at(-1)! }
}

const running = { id: 'a', status: 'running', run_id: 'A', seq: 10 }
const done = { ...running, status: 'done', seq: 20 }
const restarted = { ...running, run_id: 'B', seq: 21 }
const log = (seq: number): LogEntry => ({
  message: String(seq), level: 'info', time: '', seq, run_id: 'A',
})

beforeEach(() => vi.stubGlobal('EventSource', TestSource))
afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  TestSource.instances = []
})

it('drains late logs but rejects stale status, stale Stop and old connections', async () => {
  const { store, runner, source, app, id } = tab()
  source.send('status_snapshot', [running])
  source.send('log_entry', log(11))
  source.send('status_update', done)
  expect(runner.isRunning.value).toBe(false)
  source.send('log_entry', log(12))
  source.send('status_update', restarted)
  source.send('status_update', done)
  expect(runner.isRunning.value).toBe(true)
  expect(runner.logs.value.map(l => l.seq)).toEqual([11, 12])
  await runner.handleRun()
  expect(api.runWorkflow).not.toHaveBeenCalled()
  await runner.handleStop()
  expect(api.stopWorkflow).toHaveBeenCalledWith('a', 'B')
  expect(runner.isRunning.value).toBe(true)
  expect(TestSource.instances).toHaveLength(1)
  id.value = 'b'
  expect(live()).toHaveLength(1)
  expect(live()[0].url).toContain('workflow_id=b')
  source.send('log_entry', log(13))
  source.send('status_update', { ...done, seq: 30 })
  expect(store.getStatus('a')).toBe('running')
  expect(runner.logs.value).toEqual([])
  app.unmount()
  expect(live()).toHaveLength(1)
  expect(live()[0].url).not.toContain('workflow_id')
  store.disconnectSSE()
  expect(live()).toHaveLength(0)
})

it('merges history with overlapping live and delayed replay, preserving identical legacy lines', async () => {
  const { runner, source, store, app } = tab()
  const old = { time: '', level: 'info', message: 'same' }
  vi.mocked(api.getWorkflowLogs).mockResolvedValueOnce([old, old, log(11), log(12)])
  const refresh = runner.refreshLogs()
  source.send('log_entry', log(12))
  source.send('log_entry', log(14))
  await refresh
  source.send('log_entry', log(13))
  source.send('log_entry', log(11))
  expect(runner.logs.value.map(l => l.message)).toEqual(['same', 'same', '11', '12', '13', '14'])
  const late = runner.refreshLogs()
  runner.clearLogs()
  await late
  expect(runner.logs.value).toEqual([])
  store.disconnectSSE()
  app.unmount()
})

it('recovers on pageshow and keeps independent subscriptions across two tabs', async () => {
  const a = tab()
  const b = tab()
  for (const t of [a, b]) t.source.send('status_snapshot', [running])
  a.store.disconnectSSE()
  expect(live()).toEqual([b.source])
  b.source.send('status_update', done)
  a.store.connectSSE()
  a.store.connectSSE()
  expect(live()).toHaveLength(2)
  live()[1].send('status_snapshot', [done])
  live()[1].send('status_update', running)
  expect(a.runner.isRunning.value).toBe(false)
  expect(b.runner.isRunning.value).toBe(false)
  vi.mocked(api.getWorkflowStatus).mockResolvedValueOnce(restarted)
  await a.runner.syncStatus()
  expect(a.runner.isRunning.value).toBe(true)
  for (const t of [a, b]) {
    t.store.disconnectSSE()
    t.app.unmount()
  }
})

it('keeps one active source across 100 editor switches', () => {
  const { id, store, app } = tab()
  for (let n = 0; n < 100; n++) {
    id.value = String(n)
    expect(live()).toHaveLength(1)
  }
  store.disconnectSSE()
  app.unmount()
  expect(live()).toHaveLength(0)
})

it('ignores a delayed HTTP response after a newer reconnect snapshot', async () => {
  const { runner, source, store, app } = tab()
  vi.mocked(api.getWorkflowStatus).mockResolvedValueOnce(done)
  const old = runner.syncStatus()
  source.send('status_snapshot', [restarted])
  await old
  expect(store.getRunId('a')).toBe('B')
  expect(runner.isRunning.value).toBe(true)
  store.disconnectSSE()
  app.unmount()
})

it('cancels the fallback reconnect when a tab is hidden', () => {
  vi.useFakeTimers()
  try {
    const { store, app, source } = tab()
    source.close()
    source.dispatchEvent(new Event('error'))
    store.disconnectSSE()
    vi.advanceTimersByTime(5000)
    expect(TestSource.instances).toHaveLength(1)
    expect(live()).toHaveLength(0)
    app.unmount()
  } finally {
    vi.useRealTimers()
  }
})

it('matches activity to the current run independently of log and status delivery order', () => {
  const { runner, source, store, app } = tab()
  const active = runner.activeNodeId
  const activity = { id: 'a', run_id: 'A', seq: 12, active_node_id: 'webhook' }
  source.send('status_snapshot', [])
  source.send('node_activity', activity)
  expect(active.value).toBe('')
  source.send('status_update', running)
  expect(active.value).toBe('webhook')
  source.send('node_activity', { ...activity, active_node_id: 'delay', seq: 15 })
  source.send('node_activity', { ...activity, active_node_id: '', seq: 14 })
  source.send('node_activity', { ...activity, id: 'b', seq: 40 })
  source.send('log_entry', log(18))
  expect(active.value).toBe('delay')
  source.send('status_update', done)
  source.send('node_activity', { ...activity, seq: 19 })
  expect(active.value).toBe('')
  source.send('status_update', restarted)
  expect(active.value).toBe('')
  source.send('node_activity', { ...activity, run_id: 'B', seq: 22 })
  expect(active.value).toBe('webhook')
  source.send('node_activity', { ...activity, run_id: 'B', seq: 23, active_node_id: '' })
  expect(active.value).toBe('')
  store.disconnectSSE()
  app.unmount()
})

it('clears the trace on network errors and restores it only from the reconnected editor', () => {
  const { id, runner, store, source, app } = tab()
  const activity = { id: 'a', run_id: 'A', seq: 11, active_node_id: 'delay' }
  source.send('status_snapshot', [running])
  source.send('node_activity', activity)
  expect(runner.activeNodeId.value).toBe('delay')
  source.dispatchEvent(new Event('error'))
  source.send('node_activity', activity)
  expect(runner.activeNodeId.value).toBe('')
  expect(runner.isRunning.value).toBe(true)
  source.send('status_snapshot', [running])
  source.send('node_activity', activity)
  expect(runner.activeNodeId.value).toBe('delay')
  id.value = 'b'
  source.send('node_activity', activity)
  expect(runner.activeNodeId.value).toBe('')
  store.disconnectSSE()
  app.unmount()
})

it('blocks Run when saving fails and displays the validation errors as text', async () => {
  const { app, id, pinia, runner, store } = tab()
  const editor = useWorkflowEditorStore(pinia)
  const workflow = { id: id.value, name: 'Google Login', status: 'idle', created_at: 0, nodes: [], edges: [] }
  editor.workflow = workflow
  const detail = 'Node "Gmail <draft>" action "login": field "email" is required\n' +
    'Node "Gmail <draft>" action "login": field "password" is required'
  const saveBeforeRun = async () => { await editor.saveWorkflow(id.value) }
  vi.mocked(api.updateWorkflow).mockRejectedValueOnce(new Error(detail))
  await runner.handleRun(saveBeforeRun)

  expect(api.runWorkflow).not.toHaveBeenCalled()
  expect(ElMessage.info).not.toHaveBeenCalled()
  expect(runner.isSubmitting.value).toBe(false)

  const [option] = vi.mocked(ElMessage.error).mock.calls[0]
  const message = typeof option === 'object' && option !== null && 'message' in option ? option.message : null
  expect(isVNode(message)).toBe(true)
  const container = document.createElement('div')
  const preview = createApp({ render: () => isVNode(message) ? message : null })
  preview.mount(container)
  expect(container.textContent).toContain(detail)
  expect(container.querySelector('draft')).toBeNull()

  vi.mocked(api.updateWorkflow).mockResolvedValueOnce(workflow)
  await runner.handleRun(saveBeforeRun)
  expect(api.runWorkflow).toHaveBeenCalledOnce()
  expect(api.runWorkflow).toHaveBeenCalledWith(id.value)

  preview.unmount()
  app.unmount()
  store.disconnectSSE()
})
