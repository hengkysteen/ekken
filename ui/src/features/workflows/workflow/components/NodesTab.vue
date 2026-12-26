<template>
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
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Search, ArrowUp, ArrowDown } from '@element-plus/icons-vue'
import ListTile from '@shared/components/ListTile.vue'
import { useTheme } from '@shared/composables/useTheme'
import { useNodeStore } from '@workflows/node/stores/node'
import { groupNodesByTags } from '@workflows/node/utils/groupNodesByTags'
import { matchesSearch } from '@workflows/node/utils/search'
import type { NodeDefinition } from '@workflows/node/types/node'

const props = defineProps<{ isInitialNodeRequired: boolean }>()
const nodeStore = useNodeStore()
const search = ref('')
const { isDarkMode: isDark } = useTheme()
const iconStyle = computed(() => ({
  filter: isDark.value ? 'invert(1) brightness(1.5)' : 'none'
}))
const filteredCatalog = computed<NodeDefinition[]>(() => {
  return nodeStore.catalog.filter(n => matchesSearch(n, search.value))
})

const groupedNodes = computed(() => groupNodesByTags(filteredCatalog.value))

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

function onDragStart(event: DragEvent, node: NodeDefinition) {
  if (props.isInitialNodeRequired && !node.tags?.includes('Trigger')) {
    event.preventDefault()
    return
  }
  event.dataTransfer?.setData('application/vueflow', JSON.stringify({
    ...node,
    sourceType: 'catalog'
  }))
  if (event.dataTransfer) event.dataTransfer.effectAllowed = 'move'
}
</script>

<style scoped src="./sidebarTab.css"></style>

<style scoped>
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

.group-items {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
</style>
