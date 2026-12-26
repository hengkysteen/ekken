<template>
  <el-drawer v-model="isOpen" direction="btt" size="600" destroy-on-close resizable :show-close="false"
    class="log-drawer">
    <template #header="{ close }">
      <div style="display: flex; align-items: center; justify-content: space-between; width: 100%;">
        <div style="display: flex; align-items: center; gap: 8px;">
          <el-icon :size="16" style="display: flex;">
            <Monitor />
          </el-icon>
          <span style="font-weight: 600;">{{ workflowName ? `${workflowName} Logs` : 'Workflow Logs' }}</span>
        </div>
        <div v-loading="loading" style="display: flex; align-items: center; gap: 8px;">
          <el-button link @click="copyAllLogs" :disabled="loading || !logs?.length">
            Copy
          </el-button>
          <el-button link @click="clearLogs" :disabled="loading">
            Clear
          </el-button>
          <el-button link @click="deleteLogs" :disabled="loading">
            Delete
          </el-button>
          <el-button link @click="close" style="margin-left: 8px;">
            <el-icon :size="20">
              <Close />
            </el-icon>
          </el-button>
        </div>
      </div>
    </template>
    <el-scrollbar ref="scrollbarRef" class="log-scrollbar">
      <div v-loading="loading" style="padding: 20px; min-height: 100%;">
        <div v-if="!loading && (!logs || logs.length === 0)"
          style="display: flex; align-items: center; justify-content: center; min-height: 400px; width: 100%;">
          <el-empty description="Empty" :image-size="80">
            <template #image>
              <el-icon color="var(--el-text-color-placeholder)" :size="64">
                <Monitor />
              </el-icon>
            </template>
          </el-empty>
        </div>
        <div v-else-if="!loading" class="log-container">
          <LogEntryItem v-for="{ id, entry, media } in displayLogs" :key="id"
            :entry="entry" :media="media" :expanded="expandedId === id" :mode="getViewMode(id, media)"
            :csv-rows="media ? csvCache[media.url] : undefined"
            :csv-loading="media ? csvLoading[media.url] : undefined"
            :csv-error="media ? csvErrors[media.url] : undefined"
            @toggle="toggleExpand(id, media)" @mode="setViewMode(id, $event, media)" @open="openLightbox" />
        </div>
      </div>
    </el-scrollbar>
  </el-drawer>

  <!-- Full-size Media Lightbox Modal -->
  <el-dialog v-model="lightboxVisible" width="85%" top="4vh" append-to-body destroy-on-close
    class="log-media-lightbox">
    <template #header>
      <div class="lightbox-header">
        <div class="lightbox-title-group">
          <span class="lightbox-title">{{ lightboxMedia?.name || 'Media Preview' }}</span>
          <span v-if="lightboxMedia?.path" class="lightbox-path">{{ lightboxMedia.path }}</span>
        </div>
        <a v-if="lightboxMedia?.url && !lightboxMedia.url.startsWith('data:')" :href="lightboxMedia.url"
          target="_blank" rel="noopener" class="lightbox-open-link">
          Open in new tab
        </a>
      </div>
    </template>

    <div v-if="lightboxMedia" class="lightbox-body">
      <img v-if="lightboxMedia.kind === 'image'" :src="lightboxMedia.url" :alt="lightboxMedia.name || 'Preview'"
        class="lightbox-image" />
      <video v-else-if="lightboxMedia.kind === 'video'" :src="lightboxMedia.url" controls autoplay
        class="lightbox-video" />
      <iframe v-else-if="lightboxMedia.kind === 'pdf'" :src="lightboxMedia.url" class="lightbox-pdf"
        title="PDF Full Preview" />
      <div v-else-if="lightboxMedia.kind === 'csv'" class="csv-table-wrap csv-table-wrap--full">
        <CsvTable v-if="csvCache[lightboxMedia.url]?.length" :rows="csvCache[lightboxMedia.url]" />
      </div>
    </div>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed, ref, reactive, nextTick, watch } from 'vue'
import { Monitor, Close } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { notifyError } from '@shared/utils/notifyError'
import { workflowApi as api, type LogEntry, type LogMedia } from '@workflows/workflow/api'
import { resolveEntryMedia, formatTime, formatRaw } from '@workflows/workflow/utils/logMedia'
import { createLogEntryKey } from '../utils/logIdentity'
import { useLogMedia } from '../composables/useLogMedia'
import CsvTable from './CsvTable.vue'
import LogEntryItem from './LogEntryItem.vue'

export type { LogEntry, LogMedia }

const props = defineProps<{
  show: boolean
  workflowId: string
  workflowName?: string
  logs: LogEntry[]
  refreshLogs: () => Promise<void>
}>()

const emit = defineEmits<{
  (e: 'update:show', val: boolean): void
  (e: 'clear'): void
}>()

const loading = ref(false)
const scrollbarRef = ref()
const expandedId = ref<string | null>(null)
const viewModes = reactive(new Map<string, 'render' | 'raw'>())
const getEntryKey = createLogEntryKey()

const displayLogs = computed(() => props.logs.map((entry, index) => ({
  id: getEntryKey(entry, index),
  entry,
  media: resolveEntryMedia(entry),
})))
const { csvCache, csvLoading, csvErrors, lightboxVisible, lightboxMedia, openLightbox, ensureCsvLoaded } = useLogMedia()

function getViewMode(id: string, media: LogMedia | null): 'render' | 'raw' {
  return viewModes.get(id) || (media ? 'render' : 'raw')
}

function setViewMode(id: string, mode: 'render' | 'raw', media: LogMedia | null) {
  viewModes.set(id, mode)
  if (mode === 'render' && media?.kind === 'csv') ensureCsvLoaded(media.url)
}

function toggleExpand(id: string, media: LogMedia | null) {
  if (expandedId.value === id) {
    expandedId.value = null
  } else {
    expandedId.value = id
    if (media?.kind === 'csv' && getViewMode(id, media) === 'render') {
      ensureCsvLoaded(media.url)
    }
  }
}

const isOpen = computed({
  get: () => props.show,
  set: (val) => emit('update:show', val)
})

async function deleteLogs() {
  const workflowId = props.workflowId
  try {
    await ElMessageBox.confirm('Are you sure you want to delete all logs?', 'Delete Logs', { type: 'warning' })
  } catch (err) {
    if (err !== 'cancel' && err !== 'close') notifyError(err, 'Failed to open delete confirmation')
    return
  }

  if (!workflowId || workflowId !== props.workflowId) return
  try {
    await api.deleteWorkflowLogs(workflowId)
    if (workflowId === props.workflowId) clearLogs()
    ElMessage.success('Logs deleted')
  } catch (err) {
    notifyError(err, 'Failed to delete logs')
  }
}

async function fetchLogs() {
  if (!props.workflowId) return
  loading.value = true
  try {
    await props.refreshLogs()
  } finally {
    loading.value = false
    scrollToBottom()
  }
}

function clearLogs() {
  emit('clear')
  resetEntryState()
}

function resetEntryState() {
  expandedId.value = null
  viewModes.clear()
}

async function copyAllLogs() {
  if (!props.logs) return
  const content = props.logs.map(entry => {
    const time = formatTime(entry.time)
    const level = (entry.level || 'INFO').toUpperCase()
    const message = entry.message || ''
    let logLine = `${time} [${level}] ${message}`

    // Include raw JSON data if available
    if (entry.raw) {
      logLine += `\n${formatRaw(entry.raw)}`
    }
    return logLine
  }).join('\n')

  try {
    await navigator.clipboard.writeText(content)
    ElMessage.success('All logs (including responses) copied')
  } catch (err) {
    notifyError(err, 'Failed to copy logs')
  }
}

function scrollToBottom() {
  nextTick(() => {
    if (scrollbarRef.value) {
      const wrapRef = scrollbarRef.value.wrapRef
      if (wrapRef) {
        wrapRef.scrollTop = wrapRef.scrollHeight
      }
    }
  })
}

watch(isOpen, (val) => {
  if (val) {
    fetchLogs()
  }
})

watch(() => props.workflowId, resetEntryState)
watch(displayLogs, (logs) => {
  const ids = new Set(logs.map(({ id }) => id))
  if (expandedId.value !== null && !ids.has(expandedId.value)) expandedId.value = null
  for (const id of viewModes.keys()) {
    if (!ids.has(id)) viewModes.delete(id)
  }
  scrollToBottom()
})
</script>
<style>
.log-drawer .el-drawer__header {
  margin-bottom: 0 !important;
  padding-bottom: 12px !important;
  border-bottom: 1px solid var(--el-border-color-lighter);
}

.log-drawer .el-drawer__body {
  padding: 0;
  overflow: hidden;
}

.log-scrollbar {
  height: 100%;
}

.log-container {
  display: flex;
  flex-direction: column;
}

.csv-table-wrap {
  width: 100%;
  max-height: 280px;
  overflow: auto;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 4px;
}

.csv-table-wrap--full {
  max-height: 75vh;
}

.lightbox-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding-right: 24px;
}

.lightbox-title-group {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.lightbox-title {
  font-weight: 600;
  font-size: 15px;
}

.lightbox-path {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  word-break: break-all;
}

.lightbox-open-link {
  font-size: 13px;
  color: var(--el-color-primary);
  text-decoration: none;
  flex-shrink: 0;
}

.lightbox-open-link:hover {
  text-decoration: underline;
}

.lightbox-body {
  display: flex;
  justify-content: center;
  align-items: center;
  min-height: 200px;
}

.lightbox-image {
  max-width: 100%;
  max-height: 78vh;
  object-fit: contain;
  border-radius: 4px;
}

.lightbox-video {
  max-width: 100%;
  max-height: 78vh;
  background: #000;
  border-radius: 4px;
}

.lightbox-pdf {
  width: 100%;
  height: 78vh;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 4px;
  background: #fff;
}
</style>
