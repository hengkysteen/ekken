<template>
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
              <el-button link circle size="small" @click.stop="emit('delete-item', item.id)">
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
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { Search, Delete } from '@element-plus/icons-vue'
import ListTile from '@shared/components/ListTile.vue'
import { useTheme } from '@shared/composables/useTheme'
import { useNodeStore } from '@workflows/node/stores/node'
import { matchesMyNodeSearch } from '@workflows/node/utils/search'
import { getActionType } from '@workflows/node/utils/node'
import type { MyNodesItem } from '@workflows/mynode/types'

const props = defineProps<{ isInitialNodeRequired: boolean; mynodesItems: MyNodesItem[] }>()
const emit = defineEmits<{ 'delete-item': [id: string] }>()
const nodeStore = useNodeStore()
const mynodesSearch = ref('')
const { isDarkMode: isDark } = useTheme()
const iconStyle = computed(() => ({
  filter: isDark.value ? 'invert(1) brightness(1.5)' : 'none'
}))

const filteredMyNodesItems = computed<MyNodesItem[]>(() => {
  return props.mynodesItems.filter(item => matchesMyNodeSearch(item, mynodesSearch.value))
})

function isTriggerItem(item: { type?: string; tags?: string[] }): boolean {
  if (item.tags?.includes('Trigger')) return true
  if (item.type) {
    return !!nodeStore.findDef(item.type)?.tags?.includes('Trigger')
  }
  return false
}

function onMyNodesDragStart(event: DragEvent, item: MyNodesItem) {
  if (props.isInitialNodeRequired && !isTriggerItem(item)) {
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
</script>

<style scoped src="./sidebarTab.css"></style>

<style scoped>
.mynodes-items {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding-top: 12px;
}
</style>
