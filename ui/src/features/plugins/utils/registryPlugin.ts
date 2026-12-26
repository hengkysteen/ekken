import type { RegistryPluginSummary } from '../api'

export function normalizeRegistryPlugin(plugin: RegistryPluginSummary) {
  const { icon, tags, actions } = plugin.kind_meta ?? {}
  return {
    ...plugin,
    icon: typeof icon === 'string' && icon.trim() ? icon : '',
    tags: Array.isArray(tags) ? tags.filter((tag): tag is string => typeof tag === 'string' && tag.trim().length > 0) : [],
    actions: Array.isArray(actions)
      ? actions
        .filter((action): action is { type: string; description?: unknown } =>
          typeof action === 'object' && action !== null && 'type' in action && typeof action.type === 'string',
        )
        .map(action => ({
          type: action.type,
          description: typeof action.description === 'string' ? action.description : '',
        }))
      : [],
  }
}

export type RegistryPluginCard = ReturnType<typeof normalizeRegistryPlugin>
