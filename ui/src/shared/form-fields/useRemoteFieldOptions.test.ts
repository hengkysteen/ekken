import { createApp, nextTick, ref, type App } from 'vue'
import { afterEach, expect, it, vi } from 'vitest'
import EkSelectField from './EkSelectField.vue'
import { useRemoteFieldOptions } from './useRemoteFieldOptions'

vi.mock('./EkFormItem.vue', async () => {
  const { defineComponent, h } = await import('vue')
  return {
    default: defineComponent({
      setup(_, { slots }) {
        return () => h('div', slots.default?.())
      },
    }),
  }
})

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

it('exposes the server error, falls back to the HTTP status and clears the error on retry', async () => {
  const fetchMock = vi.fn<typeof fetch>()
    .mockResolvedValueOnce(Response.json({ error: 'Provider rejected the API key' }, { status: 502 }))
    .mockResolvedValueOnce(new Response('Bad Gateway', { status: 502 }))
    .mockResolvedValueOnce(Response.json(['model']))
  vi.stubGlobal('fetch', fetchMock)
  const field = mountOptions(() => ({
    config: { endpoint: '/api/llm/models', method: 'POST', fetch_on_open: true },
  }))

  await field.load()
  expect(field.error.value).toBe('Provider rejected the API key')
  expect(field.loading.value).toBe(false)
  await field.load()
  expect(field.error.value).toBe('Failed to load options (HTTP 502)')
  await field.load()
  expect(field.error.value).toBe('')
  expect(field.options.value).toEqual(['model'])
})

it('shows the name for a saved chat ID and its inline helper when opening the form', async () => {
  const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(Response.json([{ value: '42', label: 'Example chat' }]))
  vi.stubGlobal('fetch', fetchMock)
  const root = document.createElement('div')
  app = createApp(EkSelectField, {
    modelValue: '42',
    field: {
      key: 'chat',
      label: 'Chat Filter',
      helper_text: 'Choose a chat or type an @username or chat ID.',
      remote_select: { endpoint: '/api/options', fetch_on_open: false },
    },
  })
  app.mount(root)

  await vi.waitFor(() => expect(root.querySelector('.el-select__placeholder')?.textContent).toContain('Example chat'))
  expect(root.textContent).toContain('Choose a chat or type an @username or chat ID.')
  expect(fetchMock).toHaveBeenCalledOnce()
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
