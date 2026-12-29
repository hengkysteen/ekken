<template>
  <el-button dashed @click="triggerImport" :loading="loading">Import</el-button>
  <input ref="fileInputRef" type="file" accept=".json" hidden @change="handleFileSelect">
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { ElMessage } from 'element-plus'
import { getErrorMessage } from '@shared/utils/getErrorMessage'
import { workflowApi as api, type Workflow } from '@workflows/workflow/api'
import { useWorkflowStore } from '@workflows/workflow/stores/workflow'
import { sanitizeWorkflowPayload } from '@workflows/workflow/utils/workflowMappingUtils'

const emit = defineEmits<{
  success: []
}>()

const store = useWorkflowStore()
const loading = ref(false)
const fileInputRef = ref<HTMLInputElement | null>(null)

function triggerImport() {
  fileInputRef.value?.click()
}

async function handleFileSelect(event: Event) {
  const file = (event.target as HTMLInputElement).files?.[0]
  if (!file) return

  try {
    loading.value = true
    const text = await file.text()
    const workflow: Partial<Workflow> = sanitizeWorkflowPayload(JSON.parse(text) as Workflow)
    delete workflow.id
    delete workflow.created_at
    delete workflow.updated_at
    delete workflow.last_run_at
    workflow.status = 'idle'
    
    await api.createWorkflow(workflow)
    await store.fetchWorkflows()
    
    ElMessage.success('Imported successfully')
    emit('success')
  } catch (err) {
    ElMessage.error('Import failed: ' + getErrorMessage(err))
  } finally {
    loading.value = false
    if (fileInputRef.value) {
      fileInputRef.value.value = ''
    }
  }
}
</script>
