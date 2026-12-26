<template>
  <el-dialog v-model="visible" title="Save to My Nodes" width="340px"
    @closed="reset">
    <el-form label-position="top">
      <el-form-item label="Name">
        <el-input v-model="name" placeholder="Name" />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="visible = false">Cancel</el-button>
      <el-button type="primary" :disabled="!name.trim()" :loading="saving" @click="confirmSaveToMyNodes">Save</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { ElMessage } from 'element-plus'
import type { FlowNodeData } from '@workflows/node/types/node'
import { useMyNodeStore } from '@workflows/mynode/stores/mynode'

const visible = defineModel<boolean>({ required: true })
const props = defineProps<{ nodeData: FlowNodeData | null }>()
const emit = defineEmits<{ saved: []; closed: [] }>()
const mynodeStore = useMyNodeStore()
const name = ref('')
const saving = ref(false)

function reset() {
  name.value = ''
  emit('closed')
}

async function confirmSaveToMyNodes() {
  if (saving.value || !name.value.trim() || !props.nodeData) return
  saving.value = true
  try {
    await mynodeStore.saveItem(name.value, props.nodeData)
    ElMessage.success('Saved to My Nodes')
    visible.value = false
    emit('saved')
  } catch {
    ElMessage.error('Failed to save')
  } finally {
    saving.value = false
  }
}
</script>
