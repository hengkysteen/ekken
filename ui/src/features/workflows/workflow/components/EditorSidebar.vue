<template>
  <div class="node-sidebar">
    <el-tabs v-model="activeTab" class="sidebar-tabs" stretch>
      <el-tab-pane label="Nodes" name="nodes">
        <div class="tab-content">
          <div class="sidebar-header sidebar-header-row">
            <el-input v-model="search" placeholder="Search nodes..." clearable>
              <template #prefix>
                <el-icon>
                  <Search />
                </el-icon>
              </template>
            </el-input>
            <el-tooltip :content="allExpanded ? 'Collapse all' : 'Expand all'" placement="bottom" :show-after="300">
              <el-button
                class="collapse-toggle-btn"
                :disabled="groupedNodes.length === 0"
                @click="toggleExpandAll"
              >
                <el-icon>
                  <ArrowUp v-if="allExpanded" />
                  <ArrowDown v-else />
                </el-icon>
              </el-button>
            </el-tooltip>
          </div>
          <el-scrollbar class="sidebar-body">
            <el-collapse v-model="expandedNames">
              <el-collapse-item v-for="group in groupedNodes" :key="group.name" :title="group.name" :name="group.name">
                <div class="group-items">
                  <div v-for="node in group.nodes" :key="node.type"
                    :draggable="!(isInitialNodeRequired && !node.tags?.includes('Trigger'))"
                    @dragstart="onDragStart($event, node)">
                    <list-tile dense :disabled="isInitialNodeRequired && !node.tags?.includes('Trigger')">
                      <template #leading>
                        <img v-if="node.icon" :src="node.icon" alt="" class="sidebar-node-icon" :style="iconStyle" />
                      </template>
                      <template #title>
                        <el-text size="small" bold>{{ node.label }}</el-text>
                      </template>
                      <template #subtitle>
                        <el-text size="small" type="info" truncated>{{ node.description }}</el-text>
                      </template>
                    </list-tile>
                  </div>
                </div>
              </el-collapse-item>
            </el-collapse>
          </el-scrollbar>
        </div>
      </el-tab-pane>
      <el-tab-pane label="My Nodes" name="mynodes">
        <div class="tab-content">
          <div class="sidebar-header">
            <el-input v-model="mynodesSearch" placeholder="Search my nodes..." clearable>
              <template #prefix>
                <el-icon>
                  <Search />
                </el-icon>
              </template>
            </el-input>
          </div>
          <el-scrollbar class="sidebar-body">
            <div v-if="filteredMyNodesItems.length === 0" class="mynodes-empty">
              <el-empty :image-size="60" v-if="!mynodesSearch" description="No saved nodes yet">

              </el-empty>
              <el-empty v-else description="No matching nodes" />
            </div>
            <div v-else class="mynodes-items">
              <div v-for="item in filteredMyNodesItems" :key="item.id"
                :draggable="!(isInitialNodeRequired && !isTriggerItem(item))"
                @dragstart="onMyNodesDragStart($event, item)">
                <list-tile dense :disabled="isInitialNodeRequired && !isTriggerItem(item)">
                  <template #leading>
                    <img v-if="item.icon" :src="item.icon" alt="" class="sidebar-node-icon" :style="iconStyle" />
                  </template>
                  <template #title>
                    <el-text size="small" bold>{{ item.name }}</el-text>
                  </template>
                  <template #subtitle>
                    <el-space :size="4">
                      <el-text size="small" type="primary" bold>{{ getActionType(item.action) }}</el-text>
                    </el-space>
                  </template>
                  <template #trailing>
                    <el-button link circle size="small" @click.stop="onDeleteMyNodesItem(item.id)">
                      <el-icon>
                        <Delete />
                      </el-icon>
                    </el-button>
                  </template>
                </list-tile>
              </div>
            </div>
          </el-scrollbar>
        </div>
      </el-tab-pane>
      <el-tab-pane label="Variables" name="variables">
        <div class="tab-content">
          <div class="sidebar-header">
            <el-input v-model="variablesSearch" placeholder="Search variables..." clearable>
              <template #prefix>
                <el-icon>
                  <Search />
                </el-icon>
              </template>
            </el-input>
          </div>
          <el-scrollbar class="sidebar-body">
            <div v-if="filteredVariables.length === 0" class="mynodes-empty">
              <el-empty :image-size="60" v-if="!variablesSearch" description="No variables yet" />
              <el-empty :image-size="60" v-else description="No matching variables" />
            </div>
            <div v-else class="variable-items">
              <div
                v-for="item in filteredVariables"
                :key="item.name || item.syntax"
                class="variable-card"
              >
                <div class="variable-card-header">
                  <el-text size="small" bold truncated>{{ item.label }}</el-text>
                  <el-tooltip :content="copiedSyntax === item.syntax ? 'Copied' : 'Copy'" placement="top" :show-after="300">
                    <el-button
                      link
                      circle
                      size="small"
                      class="variable-copy-btn"
                      @click="copyVariable(item.syntax)"
                    >
                      <el-icon>
                        <Check v-if="copiedSyntax === item.syntax" />
                        <CopyDocument v-else />
                      </el-icon>
                    </el-button>
                  </el-tooltip>
                </div>
                <code class="variable-syntax">{{ item.syntax }}</code>
                <div class="variable-desc">{{ item.description }}</div>
                <div v-if="item.examples?.length || item.notes?.length" class="variable-card-footer">
                  <el-button
                    link
                    type="primary"
                    size="small"
                    class="variable-detail-btn"
                    @click="openVariableDetail(item)"
                  >
                    Details
                  </el-button>
                </div>
              </div>
            </div>
          </el-scrollbar>
        </div>
      </el-tab-pane>
    </el-tabs>

    <el-dialog
      v-model="detailDialogVisible"
      :title="selectedVariable?.label || 'Variable Details'"
      width="640px"
      align-center
      append-to-body
      destroy-on-close
      class="variable-detail-dialog"
    >
      <div v-if="selectedVariable" class="variable-detail-body">
        <p class="variable-detail-desc">{{ selectedVariable.description }}</p>

        <div v-if="selectedVariable.examples?.length" class="variable-detail-section">
          <div class="variable-detail-section-title">Arguments &amp; Examples</div>
          <div class="variable-examples-list">
            <div
              v-for="ex in selectedVariable.examples"
              :key="ex.syntax"
              class="variable-example-row"
            >
              <div class="variable-example-top">
                <code class="variable-example-syntax">{{ ex.syntax }}</code>
                <div class="variable-example-actions">
                  <span class="variable-example-output">{{ ex.example }}</span>
                  <el-tooltip :content="copiedSyntax === ex.syntax ? 'Copied' : 'Copy'" placement="top" :show-after="300">
                    <el-button
                      link
                      circle
                      size="small"
                      class="variable-copy-btn"
                      @click="copyVariable(ex.syntax)"
                    >
                      <el-icon>
                        <Check v-if="copiedSyntax === ex.syntax" />
                        <CopyDocument v-else />
                      </el-icon>
                    </el-button>
                  </el-tooltip>
                </div>
              </div>
              <div class="variable-example-desc">{{ ex.description }}</div>
            </div>
          </div>
        </div>

        <div v-if="selectedVariable.notes?.length" class="variable-detail-notes">
          <div v-for="(note, idx) in selectedVariable.notes" :key="idx" class="variable-detail-note">
            {{ note }}
          </div>
        </div>
      </div>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { Search, Delete, ArrowUp, ArrowDown, CopyDocument, Check } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import type { NodeDefinition } from '@workflows/node/types/node'
import type { MyNodesItem } from '@workflows/mynode/types'
import type { BuiltinVariableSpec } from '@workflows/node/api'
import ListTile from '@shared/components/ListTile.vue'
import { useNodeStore } from '@workflows/node/stores/node'

type CatalogNode = NodeDefinition & { icon?: string }
type WorkflowNodeSummary = { id: string }
type GroupedNodes = { name: string; nodes: CatalogNode[] }

const nodeStore = useNodeStore()

const props = withDefaults(defineProps<{
  workflowNodes?: WorkflowNodeSummary[]
  mynodesItems?: MyNodesItem[]
  mynodesTabKey?: number
}>(), {
  workflowNodes: () => [],
  mynodesItems: () => [] as MyNodesItem[],
  mynodesTabKey: 0
})

const emit = defineEmits<{
  (e: 'delete-mynodes-item', id: string): void
  (e: 'add-node', node: any): void
}>()

const activeTab = ref('nodes')
const search = ref('')
const mynodesSearch = ref('')
const variablesSearch = ref('')
const copiedSyntax = ref('')
const detailDialogVisible = ref(false)
const selectedVariable = ref<BuiltinVariableSpec | null>(null)
let copiedTimer: ReturnType<typeof setTimeout> | undefined

function openVariableDetail(item: BuiltinVariableSpec) {
  selectedVariable.value = item
  detailDialogVisible.value = true
}

const filteredVariables = computed<BuiltinVariableSpec[]>(() => {
  const list = nodeStore.variables
  const q = variablesSearch.value.trim().toLowerCase()
  if (!q) return list
  return list.filter(item =>
    item.name.toLowerCase().includes(q) ||
    item.label.toLowerCase().includes(q) ||
    item.syntax.toLowerCase().includes(q) ||
    item.description.toLowerCase().includes(q) ||
    item.examples?.some(ex =>
      ex.syntax.toLowerCase().includes(q) ||
      ex.description.toLowerCase().includes(q)
    ) ||
    item.notes?.some(note => note.toLowerCase().includes(q))
  )
})

async function copyVariable(syntax: string) {
  try {
    await navigator.clipboard.writeText(syntax)
    copiedSyntax.value = syntax
    clearTimeout(copiedTimer)
    copiedTimer = setTimeout(() => {
      if (copiedSyntax.value === syntax) copiedSyntax.value = ''
    }, 1500)
    ElMessage.success(`Copied ${syntax}`)
  } catch {
    ElMessage.error('Failed to copy variable')
  }
}

// Watch mynodesTabKey to auto-switch to mynodes tab
watch(() => props.mynodesTabKey, () => {
  activeTab.value = 'mynodes'
})

const isInitialNodeRequired = computed(() => props.workflowNodes.length === 0)

import { useTheme } from '../../../../shared/composables/useTheme'
const { isDarkMode: isDark } = useTheme()
import { matchesSearch, matchesMyNodeSearch } from '../../node/utils/search'
import { getActionType } from '../../node/utils/node'

const iconStyle = computed(() => ({
  filter: isDark.value ? 'invert(1) brightness(1.5)' : 'none'
}))

const filteredMyNodesItems = computed<MyNodesItem[]>(() => {
  return props.mynodesItems.filter(item => matchesMyNodeSearch(item, mynodesSearch.value))
})

const filteredCatalog = computed<CatalogNode[]>(() => {
  return nodeStore.catalog.filter(n => matchesSearch(n, search.value))
})

const groupedNodes = computed<GroupedNodes[]>(() => {
  const groups: Record<string, GroupedNodes> = {}
  for (const node of filteredCatalog.value) {
    const tags = (node.tags && node.tags.length > 0) ? Array.from(new Set(node.tags)) : ['Other']
    for (const g of tags) {
      if (!groups[g]) groups[g] = { name: g, nodes: [] }
      groups[g].nodes.push(node)
    }
  }
  return Object.values(groups)
})

const expandedNames = ref<string[]>([])

const allExpanded = computed(() =>
  groupedNodes.value.length > 0 && expandedNames.value.length >= groupedNodes.value.length
)

function toggleExpandAll() {
  if (allExpanded.value) {
    expandedNames.value = []
  } else {
    expandedNames.value = groupedNodes.value.map(g => g.name)
  }
}

watch(groupedNodes, (val) => {
  expandedNames.value = val.map(g => g.name)
}, { immediate: true })

function onDragStart(event: DragEvent, node: CatalogNode) {
  if (isInitialNodeRequired.value && !node.tags?.includes('Trigger')) {
    event.preventDefault()
    return
  }
  event.dataTransfer?.setData('application/vueflow', JSON.stringify({
    ...node,
    sourceType: 'catalog'
  }))
  if (event.dataTransfer) event.dataTransfer.effectAllowed = 'move'
}

function isTriggerItem(item: { type?: string; tags?: string[] }): boolean {
  if (item.tags?.includes('Trigger')) return true
  if (item.type) {
    return !!nodeStore.findDef(item.type)?.tags?.includes('Trigger')
  }
  return false
}

function onMyNodesDragStart(event: DragEvent, item: any) {
  if (isInitialNodeRequired.value && !isTriggerItem(item)) {
    event.preventDefault()
    return
  }
  const dragData = {
    type: item.type,
    label: item.label,
    tags: item.tags?.length ? item.tags : nodeStore.findDef(item.type)?.tags,
    icon: item.icon,
    action: item.action,
    sourceType: 'mynodes',
    name: item.name
  }
  event.dataTransfer?.setData('application/vueflow', JSON.stringify(dragData))
  if (event.dataTransfer) event.dataTransfer.effectAllowed = 'move'
}

function onDeleteMyNodesItem(id: string) {
  emit('delete-mynodes-item', id)
}
</script>

<style scoped>
.node-sidebar {
  height: 100%;
  background-color: var(--el-bg-color);
  border-left: 1px solid var(--el-border-color);
}

.sidebar-tabs {
  height: 100%;
}

:deep(.el-tabs__header) {
  margin-bottom: 0;
}

:deep(.el-tabs__nav-wrap) {
  padding: 0 12px;
}

:deep(.el-tabs__item) {
  padding: 0 8px;
  font-size: 12px;
  font-weight: 600;
  letter-spacing: 0.03em;
  text-transform: uppercase;
  color: var(--el-text-color-secondary);
}

:deep(.el-tabs__item:hover),
:deep(.el-tabs__item.is-active) {
  color: var(--el-color-primary);
}

:deep(.el-tabs__content),
:deep(.el-tab-pane) {
  height: 100%;
  overflow: hidden;
}

.tab-content {
  height: 100%;
  display: flex;
  flex-direction: column;
}

.sidebar-header {
  padding: 12px;
  border-bottom: 1px solid var(--el-border-color-lighter);
}

.sidebar-header-row {
  display: flex;
  align-items: center;
  gap: 6px;
}

.sidebar-header-row :deep(.el-input) {
  flex: 1;
  min-width: 0;
}

.collapse-toggle-btn {
  padding: 8px;
  flex-shrink: 0;
}

.sidebar-body {
  flex: 1;
  min-height: 0;
  padding: 0 12px;
}

:deep(.el-collapse) {
  border: none;
}

:deep(.el-collapse-item__header) {
  font-weight: bold;
  font-size: 13px;
  color: var(--el-text-color-regular);
  height: 48px;
  background-color: transparent !important;
}

:deep(.el-collapse-item__wrap) {
  background-color: transparent !important;
  border-bottom: none;
}

:deep(.el-collapse-item__content) {
  padding-bottom: 12px;
  background-color: transparent !important;
}

:deep(.list-tile) {
  background-color: transparent !important;
}

.group-items {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.sidebar-node-icon {
  width: 24px;
  height: 24px;
  object-fit: contain;
  flex-shrink: 0;
}

.empty-hint {
  font-size: 12px;
  color: var(--el-text-color-placeholder);
  text-align: center;
  padding: 0 20px;
}

.mynodes-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 300px;
}

.mynodes-items {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding-top: 12px;
}

.variable-items {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px 0;
}

.variable-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 10px;
  border-radius: 8px;
  border: 1px solid var(--el-border-color-lighter);
  background-color: var(--el-fill-color-blank);
}

.variable-card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.variable-copy-btn {
  flex-shrink: 0;
  color: var(--el-text-color-secondary);
}

.variable-copy-btn:hover {
  color: var(--el-color-primary);
}

.variable-syntax {
  display: block;
  font-family: var(--el-font-family-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  font-size: 11px;
  line-height: 1.4;
  color: var(--el-color-primary);
  background-color: var(--el-fill-color);
  padding: 4px 6px;
  border-radius: 4px;
  word-break: break-all;
}

.variable-desc {
  font-size: 11px;
  line-height: 1.4;
  color: var(--el-text-color-secondary);
}

.variable-card-footer {
  display: flex;
  justify-content: flex-end;
  margin-top: -2px;
}

.variable-detail-btn {
  padding: 0;
  height: auto;
  font-size: 11px;
  font-weight: 500;
}

.variable-detail-body {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.variable-detail-desc {
  margin: 0;
  font-size: 13px;
  line-height: 1.5;
  color: var(--el-text-color-regular);
}

.variable-detail-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.variable-detail-section-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}

.variable-examples-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-height: 360px;
  overflow-y: auto;
  padding-right: 4px;
}

.variable-example-row {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 8px 10px;
  border-radius: 6px;
  border: 1px solid var(--el-border-color-lighter);
  background-color: var(--el-fill-color-blank);
}

.variable-example-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.variable-example-syntax {
  font-family: var(--el-font-family-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  font-size: 12px;
  color: var(--el-color-primary);
  background-color: var(--el-fill-color);
  padding: 2px 6px;
  border-radius: 4px;
}

.variable-example-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.variable-example-output {
  font-family: var(--el-font-family-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  font-size: 11.5px;
  color: var(--el-text-color-secondary);
}

.variable-example-desc {
  font-size: 12px;
  line-height: 1.4;
  color: var(--el-text-color-secondary);
}

.variable-detail-notes {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 8px 10px;
  border-radius: 6px;
  background-color: var(--el-fill-color-light);
}

.variable-detail-note {
  font-size: 11.5px;
  line-height: 1.45;
  color: var(--el-text-color-secondary);
}
</style>
