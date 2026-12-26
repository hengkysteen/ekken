import { effectScope } from 'vue'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { pluginsApi, type InstallStatus, type InstallTask } from '../api'
import { usePluginInstalls } from './usePluginInstalls'

vi.mock('element-plus', () => ({ ElMessage: { success: vi.fn(), error: vi.fn() } }))

const task = (id: string, status: InstallStatus): InstallTask => ({
  plugin_id: id, status, progress: 0, bytes_received: 0,
})

let scope: ReturnType<typeof effectScope>

beforeEach(() => {
  vi.useFakeTimers()
  scope = effectScope()
})

afterEach(() => {
  scope.stop()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

it('continues polling other installations and retries a failed status request', async () => {
  vi.spyOn(pluginsApi, 'installPlugin').mockImplementation(async id => task(id, 'queued'))
  let attempts = 0
  const getStatus = vi.spyOn(pluginsApi, 'getInstallStatus').mockImplementation(async id => {
    if (id === 'a' && ++attempts === 1) throw new Error('Status temporarily unavailable')
    return task(id, 'completed')
  })
  const refresh = vi.fn(async () => {})
  const installs = scope.run(() => usePluginInstalls(refresh))!
  await installs.installPlugin('a')
  await installs.installPlugin('b')

  await vi.advanceTimersByTimeAsync(1000)
  expect(installs.installTasks.get('b')?.status).toBe('completed')
  expect(installs.statusErrors.get('a')).toBe('Status temporarily unavailable')

  await vi.advanceTimersByTimeAsync(1000)
  expect(installs.installTasks.get('a')?.status).toBe('completed')
  expect(installs.statusErrors.has('a')).toBe(false)
  expect(refresh).toHaveBeenCalledTimes(2)
  await vi.advanceTimersByTimeAsync(1000)
  expect(getStatus.mock.calls).toEqual([['a'], ['b'], ['a']])
})

it('ignores a late poll after a stop and does not poll an active task concurrently', async () => {
  vi.spyOn(pluginsApi, 'installPlugin').mockResolvedValue(task('a', 'queued'))
  vi.spyOn(pluginsApi, 'stopInstall').mockResolvedValue(task('a', 'canceled'))
  const pending = Promise.withResolvers<InstallTask>()
  const getStatus = vi.spyOn(pluginsApi, 'getInstallStatus').mockReturnValue(pending.promise)
  const refresh = vi.fn(async () => {})
  const installs = scope.run(() => usePluginInstalls(refresh))!

  await installs.installPlugin('a')
  await vi.advanceTimersByTimeAsync(2000)
  expect(getStatus).toHaveBeenCalledOnce()

  await installs.stopInstall('a')
  pending.resolve(task('a', 'completed'))
  await pending.promise
  expect(installs.installTasks.get('a')?.status).toBe('canceled')
  expect(refresh).toHaveBeenCalledOnce()
})
