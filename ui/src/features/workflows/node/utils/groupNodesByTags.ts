import type { NodeDefinition } from '../types/node'

export function groupNodesByTags(nodes: readonly NodeDefinition[], filterGroup?: string | null) {
  const groups: Record<string, { name: string; nodes: NodeDefinition[] }> = Object.create(null)

  for (const node of nodes) {
    if (filterGroup && !node.tags?.includes(filterGroup)) continue

    const tags = filterGroup ? [filterGroup] : [...new Set(node.tags?.length ? node.tags : ['Other'])]
    for (const tag of tags) {
      const group = groups[tag] ??= { name: tag, nodes: [] }
      group.nodes.push(node)
    }
  }

  return Object.values(groups)
}
