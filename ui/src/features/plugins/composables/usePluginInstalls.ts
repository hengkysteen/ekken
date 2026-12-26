import { onScopeDispose, shallowReactive } from 'vue'
import { ElMessage } from 'element-plus'
import { getErrorMessage } from '@shared/utils/getErrorMessage'
import { notifyError } from '@shared/utils/notifyError'
import { pluginsApi as api, type InstallStatus, type InstallTask } from '../api'

const runningStatuses = new Set<InstallStatus>(['queued', 'downloading', 'verifying', 'extracting', 'installing'])

export function getInstallProgress(task?: InstallTask) {
  const status = task?.status
  return {
    percentage: status === 'completed' ? 100 : Math.round((task?.progress || 0) * 100),
    status: status === 'failed' ? 'exception' : status === 'completed' ? 'success' : status === 'canceled' ? 'warning' : undefined,
  } as const
}

export function usePluginInstalls(refreshRegistry: () => Promise<void>) {
  const installTasks = shallowReactive(new Map<string, InstallTask>())
  const statusErrors = shallowReactive(new Map<string, string>())
  const actions = shallowReactive(new Set<string>())
  const polls = new Map<string, symbol>()
  let timer: ReturnType<typeof setInterval> | undefined
  let disposed = false

  function isInstalling(id: string) {
    const status = installTasks.get(id)?.status
    return status !== undefined && runningStatuses.has(status)
  }

  function stopPolling() {
    clearInterval(timer)
    timer = undefined
  }

  function syncPolling() {
    if (!disposed && Array.from(installTasks.keys()).some(isInstalling)) {
      timer ??= setInterval(pollInstallTasks, 1000)
    } else {
      stopPolling()
    }
  }

  function pollInstallTasks() {
    for (const id of installTasks.keys()) {
      if (isInstalling(id) && !polls.has(id) && !actions.has(id)) void pollTask(id)
    }
  }

  async function pollTask(id: string) {
    const request = Symbol(id)
    polls.set(id, request)
    try {
      const task = await api.getInstallStatus(id)
      if (disposed || polls.get(id) !== request || actions.has(id)) return
      installTasks.set(id, task)
      statusErrors.delete(id)
      if (task.status === 'completed') {
        ElMessage.success(`Plugin installed: ${id}`)
        void refreshRegistry()
      } else if (task.status === 'failed') {
        ElMessage.error(task.error || `Install failed: ${id}`)
      }
    } catch (err) {
      if (!disposed && polls.get(id) === request && !actions.has(id)) {
        statusErrors.set(id, getErrorMessage(err, 'Failed to refresh install status'))
      }
    } finally {
      if (polls.get(id) === request) polls.delete(id)
      syncPolling()
    }
  }

  async function installPlugin(id: string) {
    if (disposed || actions.has(id) || isInstalling(id)) return
    actions.add(id)
    try {
      const task = await api.installPlugin(id)
      if (disposed) return
      installTasks.set(id, task)
      statusErrors.delete(id)
      ElMessage.success(`Install started: ${id}`)
      syncPolling()
    } catch (err) {
      if (!disposed) notifyError(err, 'Failed to start install')
    } finally {
      actions.delete(id)
    }
  }

  async function stopInstall(id: string) {
    if (disposed || actions.has(id) || !isInstalling(id)) return
    actions.add(id)
    try {
      const task = await api.stopInstall(id)
      if (disposed) return
      polls.delete(id)
      installTasks.set(id, task)
      statusErrors.delete(id)
      ElMessage.success(`Install stopped: ${id}`)
      syncPolling()
      await refreshRegistry()
    } catch (err) {
      if (!disposed) notifyError(err, 'Failed to stop install')
    } finally {
      actions.delete(id)
    }
  }

  onScopeDispose(() => {
    disposed = true
    stopPolling()
    polls.clear()
  })

  return { installTasks, statusErrors, actions, installPlugin, stopInstall, isInstalling }
}
