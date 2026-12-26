<template>
  <div class="node-sidebar">
    <el-tabs v-model="activeTab" class="sidebar-tabs" stretch>
      <el-tab-pane label="Nodes" name="nodes">
        <NodesTab :is-initial-node-required="isInitialNodeRequired" />
      </el-tab-pane>
      <el-tab-pane label="My Nodes" name="mynodes">
        <MyNodesTab :is-initial-node-required="isInitialNodeRequired" :mynodes-items="mynodesItems"
          @delete-item="emit('delete-mynodes-item', $event)" />
      </el-tab-pane>
      <el-tab-pane label="Variables" name="variables">
        <VariablesTab />
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { MyNodesItem } from '@workflows/mynode/types'
import type { AddNodeParams } from '../composables/useWorkflowActions'
import NodesTab from './NodesTab.vue'
import MyNodesTab from './MyNodesTab.vue'
import VariablesTab from './VariablesTab.vue'

const props = withDefaults(defineProps<{
  workflowNodes?: { id: string }[]
  mynodesItems?: MyNodesItem[]
  mynodesTabKey?: number
}>(), { workflowNodes: () => [], mynodesItems: () => [], mynodesTabKey: 0 })

const emit = defineEmits<{
  'delete-mynodes-item': [id: string]
  'add-node': [node: AddNodeParams]
}>()

const activeTab = ref('nodes')
const isInitialNodeRequired = computed(() => props.workflowNodes.length === 0)

watch(() => props.mynodesTabKey, () => {
  activeTab.value = 'mynodes'
})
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
</style>
