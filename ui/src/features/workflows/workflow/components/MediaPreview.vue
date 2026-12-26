<template>
  <div class="media-render-box">
    <template v-if="media.kind === 'image'">
      <img :src="media.url" :alt="media.name || 'Preview image'"
        class="media-image-thumb" @click="emit('open', media)" />
      <div class="media-hint">Click image to view full size</div>
    </template>

    <template v-else-if="media.kind === 'video'">
      <video :src="media.url" controls preload="metadata" class="media-video" />
    </template>

    <template v-else-if="media.kind === 'audio'">
      <audio :src="media.url" controls preload="metadata" class="media-audio" />
    </template>

    <template v-else-if="media.kind === 'pdf'">
      <iframe :src="media.url" class="media-pdf" title="PDF Preview" />
    </template>

    <template v-else-if="media.kind === 'csv'">
      <div v-if="csvLoading" class="media-hint">Loading CSV...</div>
      <div v-else-if="csvError" class="media-error">
        {{ csvError }}
      </div>
      <div v-else-if="csvRows?.length" class="csv-table-wrap">
        <CsvTable :rows="csvRows" :limit="30" />
        <div v-if="csvRows.length > 31" class="media-hint">
          Showing first 30 rows — click Expand to view more.
        </div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import type { LogMedia } from '../api'
import CsvTable from './CsvTable.vue'

defineProps<{ media: LogMedia; csvRows?: string[][]; csvLoading?: boolean; csvError?: string }>()
const emit = defineEmits<{ open: [media: LogMedia] }>()
</script>

<style scoped>
.media-render-box {
  background-color: var(--el-bg-color-page);
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  padding: 12px;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 6px;
}

.media-image-thumb {
  max-width: 100%;
  max-height: 280px;
  object-fit: contain;
  border-radius: 4px;
  cursor: zoom-in;
  border: 1px solid var(--el-border-color-lighter);
  background: repeating-conic-gradient(var(--el-fill-color-light) 0% 25%, transparent 0% 50%) 50% / 16px 16px;
}

.media-video {
  max-width: 100%;
  max-height: 320px;
  border-radius: 4px;
  background: #000;
}

.media-audio {
  width: 100%;
  max-width: 480px;
}

.media-pdf {
  width: 100%;
  height: 360px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 4px;
  background: #fff;
}

.media-hint {
  font-size: 11px;
  color: var(--el-text-color-secondary);
}

.media-error {
  font-size: 12px;
  color: var(--el-color-danger);
}

.csv-table-wrap {
  width: 100%;
  max-height: 280px;
  overflow: auto;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 4px;
}
</style>
