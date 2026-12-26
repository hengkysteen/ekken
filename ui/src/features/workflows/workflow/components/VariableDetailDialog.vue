<template>
  <el-dialog
    v-model="visible"
    :title="variable?.label || 'Variable Details'"
    width="640px"
    align-center
    append-to-body
    destroy-on-close
    class="variable-detail-dialog"
  >
    <div v-if="variable" class="variable-detail-body">
      <p class="variable-detail-desc">{{ variable.description }}</p>

      <div v-if="variable.examples?.length" class="variable-detail-section">
        <div class="variable-detail-section-title">Arguments &amp; Examples</div>
        <div class="variable-examples-list">
          <div
            v-for="ex in variable.examples"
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
                    @click="emit('copy', ex.syntax)"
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

      <div v-if="variable.notes?.length" class="variable-detail-notes">
        <div v-for="(note, idx) in variable.notes" :key="idx" class="variable-detail-note">
          {{ note }}
        </div>
      </div>
    </div>
  </el-dialog>
</template>

<script setup lang="ts">
import { CopyDocument, Check } from '@element-plus/icons-vue'
import type { BuiltinVariableSpec } from '@workflows/node/api'

const visible = defineModel<boolean>({ required: true })
defineProps<{ variable: BuiltinVariableSpec | null; copiedSyntax: string }>()
const emit = defineEmits<{ copy: [syntax: string] }>()
</script>

<style scoped>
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
