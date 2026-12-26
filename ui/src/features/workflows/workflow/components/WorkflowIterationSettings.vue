<template>
  <el-button :icon="Setting" :disabled="editor.isLoading || !editor.workflow" @click="openSettings">Settings</el-button>
  <el-dialog v-model="visible" :title="title" width="min(400px, 90vw)" align-center append-to-body>
    <el-form label-position="top" @submit.prevent="saveSettings">
      <el-form-item label="Total Iterations" for="workflow-max-iterations">
        <el-input-number id="workflow-max-iterations" v-model="totalIterations" :min="1" :max="Number.MAX_SAFE_INTEGER"
          :precision="0" :disabled="saving" />
      </el-form-item>
      <el-button type="primary" native-type="submit" :disabled="!canSave" :loading="saving">Save</el-button>
    </el-form>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { Setting } from '@element-plus/icons-vue'
import { useWorkflowEditorStore } from '@workflows/workflow/stores/workflowEditor'

const props = defineProps<{
  workflowName: string
  saveWorkflow: () => Promise<boolean>
}>()

const editor = useWorkflowEditorStore()
const defaultTotalIterations = 30
const totalIterations = ref<number | undefined>(defaultTotalIterations)
const visible = ref(false)
const saving = ref(false)
const title = computed(() => `${props.workflowName.trim() || editor.workflow?.name || 'Workflow'} Settings`)
const canSave = computed(() => totalIterations.value !== undefined &&
  Number.isSafeInteger(totalIterations.value) && totalIterations.value > 0)

function openSettings() {
  totalIterations.value = editor.workflow?.max_iterations ?? defaultTotalIterations
  visible.value = true
}

async function saveSettings() {
  const workflow = editor.workflow
  if (!workflow || !canSave.value || saving.value) return

  const previous = workflow.max_iterations
  workflow.max_iterations = totalIterations.value
  saving.value = true
  let saved = false
  try {
    saved = await props.saveWorkflow()
    if (saved) visible.value = false
  } finally {
    if (!saved) workflow.max_iterations = previous
    saving.value = false
  }
}
</script>
