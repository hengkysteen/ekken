<template>
  <Handle v-for="handleId in handles" :key="handleId" :id="handleId" type="source"
    :position="handleId === 'error' ? Position.Bottom : Position.Right" :style="getOutputHandleStyle(handleId)"
    :class="['handle-output', neutral ? 'neutral' : getOutputTone(handleId)]" @click.stop="emit('add-node', handleId)">
    <el-icon class="handle-add-icon">
      <Plus />
    </el-icon>
  </Handle>
</template>

<script setup lang="ts">
import { Handle, Position } from '@vue-flow/core'
import { Plus } from '@element-plus/icons-vue'

const props = defineProps<{ handles: string[]; neutral?: boolean }>()
const emit = defineEmits<{ 'add-node': [handleType: string] }>()

const getOutputTone = (handleId: string) => {
  if (handleId === 'error') return 'error'
  if (handleId === 'success') return 'success'
  if (handleId === 'true') return 'true'
  if (handleId === 'false') return 'false'
  return 'neutral'
}
const getOutputHandleStyle = (handleId: string) => {
  if (handleId === 'error') return {}
  const validOutputHandles = props.handles.filter((h: string) => h !== 'error')
  const outputIndex = validOutputHandles.indexOf(handleId)
  const count = validOutputHandles.length
  if (count === 1) return { top: '50%' }
  const spacing = 100 / (count + 1)
  return { top: `${(outputIndex + 1) * spacing}%` }
}
</script>

<style scoped>
.handle-output {
  width: 24px;
  height: 24px;
  right: -12px;
  border: 4px solid var(--el-bg-color-overlay);
  box-shadow: var(--el-box-shadow-lighter);
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  color: white;
  transition: transform 0.2s, box-shadow 0.2s;
  transform: translateY(-50%);
  z-index: 100;
}

.handle-output:hover {
  transform: translateY(-50%) scale(1.15);
  box-shadow: var(--el-box-shadow-light);
}

.handle-add-icon {
  font-size: 14px;
  width: 14px;
  height: 14px;
  display: flex;
  align-items: center;
  justify-content: center;
}

.handle-output.success {
  background-color: var(--el-color-success);
}

.handle-output.error {
  background-color: var(--el-color-danger);
  bottom: -12px;
  transform: translateX(-50%);
  left: 50%;
  right: auto;
  top: auto !important;
}

.handle-output.warning {
  background-color: var(--el-color-warning);
}

.handle-output.info {
  background-color: var(--el-color-info);
}

.handle-output.neutral {
  background-color: var(--el-text-color-secondary);
}

.handle-output.true {
  background-color: var(--el-color-primary);
}

.handle-output.false {
  background-color: var(--el-color-warning);
}
</style>
