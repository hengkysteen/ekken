import { computed, inject, onScopeDispose, ref, shallowRef, watch, type Ref } from 'vue'

export interface RemoteFieldConfig {
  endpoint?: string
  method?: string
  query_param?: string
  params?: Record<string, string>
  fetch_on_open?: boolean
}

interface RemoteFieldSource {
  config?: RemoteFieldConfig
  dependField?: string
  dependFields?: string[]
  formModel?: Record<string, unknown>
}

function normalizeDependency(value: unknown): string {
  if (Array.isArray(value)) return value.map(item => String(item ?? '').trim()).filter(Boolean).join(',')
  return String(value ?? '').trim()
}

export function useRemoteFieldOptions<T>(
  getSource: () => RemoteFieldSource,
  normalize: (options: unknown[]) => T[],
) {
  const workflowId = inject<Ref<string> | null>('currentWorkflowId', null)
  const options = shallowRef<T[]>([])
  const loading = ref(false)
  let active: AbortController | undefined

  const source = computed(getSource)
  const dependencies = computed(() => {
    const { dependField, dependFields, formModel } = source.value
    const keys = dependFields?.length ? dependFields : dependField ? [dependField] : []
    return keys.map(key => [key, normalizeDependency(formModel?.[key])] as const)
  })
  const hasAllDependencies = computed(() => dependencies.value.every(([, value]) => value !== ''))

  const request = computed(() => {
    const config = source.value.config
    const endpoint = config?.endpoint?.trim()
    if (!config || !endpoint || !hasAllDependencies.value) return

    let url: URL
    try {
      url = new URL(endpoint, window.location.origin)
    } catch {
      return
    }

    const method = (config.method || 'GET').toUpperCase()
    const params = new Map<string, string>()
    for (const [key, value] of Object.entries(config.params ?? {})) {
      const text = String(value)
      if (text !== '$workflow_id') params.set(key, text)
      else if (workflowId?.value.trim()) params.set(key, workflowId.value.trim())
    }

    if (method === 'GET' || method === 'HEAD') {
      for (const [key, value] of params) url.searchParams.set(key, value)
      for (const [key, value] of dependencies.value) {
        const queryKey = dependencies.value.length === 1 && config.query_param ? config.query_param : key
        url.searchParams.set(queryKey, value)
      }
      return { url: url.toString(), init: { method } }
    }

    for (const [key, value] of dependencies.value) params.set(key, value)
    return {
      url: url.toString(),
      init: {
        method,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(Object.fromEntries(params)),
      },
    }
  })
  const signature = computed(() => JSON.stringify([request.value, source.value.config?.fetch_on_open === true]))

  function cancel() {
    active?.abort()
    active = undefined
    loading.value = false
  }

  async function load() {
    cancel()
    const pending = request.value
    if (!pending) {
      options.value = []
      return
    }

    const key = signature.value
    const controller = new AbortController()
    active = controller
    loading.value = true
    try {
      const response = await fetch(pending.url, { ...pending.init, signal: controller.signal })
      if (!response.ok) throw new Error(`Failed to load options: ${response.status}`)
      const data: unknown = await response.json()
      if (active === controller && key === signature.value) {
        options.value = normalize(Array.isArray(data) ? data : [])
      }
    } catch {
      if (active === controller && key === signature.value) options.value = []
    } finally {
      if (active === controller) {
        active = undefined
        loading.value = false
      }
    }
  }

  watch(signature, () => {
    if (source.value.config?.fetch_on_open) {
      cancel()
      options.value = []
    } else {
      void load()
    }
  }, { immediate: true })
  onScopeDispose(cancel)

  return { options, loading, hasAllDependencies, load }
}
