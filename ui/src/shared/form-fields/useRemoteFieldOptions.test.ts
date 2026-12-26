import { createApp, nextTick, ref, type App } from 'vue'
import { afterEach, expect, it, vi } from 'vitest'
import { useRemoteFieldOptions } from './useRemoteFieldOptions'

let app: App | undefined

function mountOptions(getSource: Parameters<typeof useRemoteFieldOptions<string>>[0]) {
  let state!: ReturnType<typeof useRemoteFieldOptions<string>>
  app = createApp({
    setup() {
      state = useRemoteFieldOptions(getSource, items => items.filter((item): item is string => typeof item === 'string'))
      return () => null
    },
  })
  app.provide('currentWorkflowId', ref('workflow A'))
  app.mount(document.createElement('div'))
  return state
}

afterEach(() => {
  app?.unmount()
  vi.unstubAllGlobals()
})

it('builds query parameters, substitutes the workflow ID and waits for open when configured', async () => {
  const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(Response.json(['option']))
  vi.stubGlobal('fetch', fetchMock)
  const field = mountOptions(() => ({
    config: { endpoint: '/api/options?existing=1', params: { exclude: '$workflow_id' }, query_param: 'ids', fetch_on_open: true },
    dependField: 'children',
    formModel: { children: [' a ', 'b'] },
  }))

  expect(fetchMock).not.toHaveBeenCalled()
  await field.load()
  const [url, init] = fetchMock.mock.calls[0]
  const params = new URL(String(url)).searchParams
  expect(Object.fromEntries(params)).toEqual({ existing: '1', exclude: 'workflow A', ids: 'a,b' })
  expect(init?.method).toBe('GET')
  expect(field.options.value).toEqual(['option'])
})

it('sends JSON for a POST endpoint and preserves zero and false dependencies', async () => {
  const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(Response.json(['option']))
  vi.stubGlobal('fetch', fetchMock)
  const field = mountOptions(() => ({
    config: { endpoint: '/api/options', method: 'post', params: { workflow: '$workflow_id' } },
    dependFields: ['count', 'enabled'],
    formModel: { count: 0, enabled: false },
  }))

  await vi.waitFor(() => expect(field.options.value).toEqual(['option']))
  const [, init] = fetchMock.mock.calls[0]
  expect(init?.method).toBe('POST')
  expect(JSON.parse(String(init?.body))).toEqual({ workflow: 'workflow A', count: '0', enabled: 'false' })
})

it('drops stale response data after a dependency changes even if fetch ignores abort', async () => {
  const first = Promise.withResolvers<Response>()
  const fetchMock = vi.fn<typeof fetch>()
    .mockReturnValueOnce(first.promise)
    .mockResolvedValueOnce(Response.json(['new']))
  vi.stubGlobal('fetch', fetchMock)
  const parent = ref('')
  const field = mountOptions(() => ({
    config: { endpoint: '/api/options' },
    dependField: 'parent',
    formModel: { parent: parent.value },
  }))

  expect(field.hasAllDependencies.value).toBe(false)
  expect(fetchMock).not.toHaveBeenCalled()
  parent.value = 'first'
  await nextTick()
  expect(fetchMock).toHaveBeenCalledOnce()
  parent.value = 'second'
  await vi.waitFor(() => expect(field.options.value).toEqual(['new']))
  expect(fetchMock.mock.calls[0][1]?.signal?.aborted).toBe(true)

  first.resolve(Response.json(['stale']))
  await first.promise
  await new Promise(resolve => setTimeout(resolve, 0))
  expect(field.options.value).toEqual(['new'])
  expect(field.loading.value).toBe(false)
})
