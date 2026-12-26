<template>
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
  <VariableDetailDialog v-model="detailDialogVisible" :variable="selectedVariable"
    :copied-syntax="copiedSyntax" @copy="copyVariable" />
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { Search, CopyDocument, Check } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import { useNodeStore } from '@workflows/node/stores/node'
import type { BuiltinVariableSpec } from '@workflows/node/api'
import VariableDetailDialog from './VariableDetailDialog.vue'

const nodeStore = useNodeStore()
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

onBeforeUnmount(() => clearTimeout(copiedTimer))
</script>

<style scoped src="./sidebarTab.css"></style>

<style scoped>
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
</style>
