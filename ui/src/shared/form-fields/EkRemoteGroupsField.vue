<template>
  <EkFormItem
    :label="label"
    :helper="helper"
    :helper-link="helperLink"
  >
    <div class="remote-groups-box">
      <div v-if="loading" class="remote-groups-box__empty">
        <el-text type="info" size="small">{{ loadingText }}</el-text>
      </div>
      <div v-else-if="groups.length === 0" class="remote-groups-box__empty">
        <el-text type="info" size="small">{{ emptyText }}</el-text>
      </div>
      <div v-else class="remote-groups-box__scroll" :style="{ maxHeight }">
        <el-collapse v-model="expandedGroups">
          <el-collapse-item
            v-for="group in groups"
            :key="group.id"
            :name="group.id"
          >
            <template #title>
              <div class="remote-groups-box__title">
                <span class="remote-groups-box__name">{{ group.title || group.id }}</span>
                <el-tag
                  v-if="group.badge"
                  size="small"
                  :type="group.status || 'info'"
                  effect="plain"
                  round
                >
                  {{ group.badge }}
                </el-tag>
              </div>
            </template>
            <div v-if="!group.items || group.items.length === 0" class="remote-groups-box__empty">
              <el-text type="info" size="small">
                {{ group.empty_text || emptyText }}
              </el-text>
            </div>
            <div v-else class="remote-groups-box__items">
              <div
                v-for="(entry, idx) in group.items"
                :key="`${group.id}:${entry.id || idx}:${entry.value}`"
                class="remote-groups-box__item-row"
              >
                <span class="remote-groups-box__item-label">{{ entry.label }}</span>
                <code class="remote-groups-box__item-value">{{ formatItemValue(group.id, entry) }}</code>
              </div>
            </div>
          </el-collapse-item>
        </el-collapse>
      </div>
    </div>
  </EkFormItem>
</template>

<script setup lang="ts">
import { ref, computed, inject, watch, type Ref } from 'vue'
import EkFormItem from './EkFormItem.vue'
import { useRemoteFieldOptions } from './useRemoteFieldOptions'

interface RemoteGroupItem {
  id?: string
  label: string
  value: string
}

interface RemoteGroup {
  id: string
  title?: string
  badge?: string
  status?: 'info' | 'warning' | 'success' | 'danger'
  empty_text?: string
  items?: RemoteGroupItem[] | null
}

interface RemoteGroupOptions {
  label?: string
  helper?: string
  helper_link?: { label?: string; url?: string }
  loading_text?: string
  empty_text?: string
  max_height?: string
  endpoint?: string
  query_param?: string
  params?: Record<string, string>
  depend_fields?: string[]
  depend_field?: string
  value_template?: string
}

const props = defineProps<{
  field?: unknown
  formModel?: Record<string, unknown>
  item?: RemoteGroupOptions & { options?: RemoteGroupOptions }
}>()

const injectedResponseVar = inject<Ref<string> | null>('nodeResponseVar', null)

const options = computed<RemoteGroupOptions>(() => ({
  ...(props.item || {}),
  ...(props.item?.options || {}),
}))

const label = computed(() => options.value.label || '')
const helper = computed(() => options.value.helper || '')
const helperLink = computed(() => options.value.helper_link)
const loadingText = computed(() => options.value.loading_text || 'Loading...')
const emptyText = computed(() => options.value.empty_text || 'No items available.')
const maxHeight = computed(() => options.value.max_height || '220px')

const expandedGroups = ref<string[]>([])
const { options: groups, loading } = useRemoteFieldOptions<RemoteGroup>(
  () => ({
    config: {
      endpoint: String(options.value.endpoint || ''),
      query_param: options.value.query_param ? String(options.value.query_param) : undefined,
      params: options.value.params,
    },
    dependFields: Array.isArray(options.value.depend_fields) ? options.value.depend_fields.map(String) : undefined,
    dependField: options.value.depend_field ? String(options.value.depend_field) : undefined,
    formModel: props.formModel,
  }),
  items => items.filter((item): item is RemoteGroup =>
    typeof item === 'object' && item !== null && 'id' in item && typeof item.id === 'string' &&
    (!('title' in item) || typeof item.title === 'string') &&
    (!('items' in item) || item.items === null || Array.isArray(item.items)),
  ),
)

watch(groups, (items) => {
  if (items.length === 1) {
    expandedGroups.value = [items[0].id]
  } else {
    const ids = new Set(items.map(group => group.id))
    expandedGroups.value = expandedGroups.value.filter(id => ids.has(id))
  }
})

function normalizeTemplateToken(raw: string): string {
  return raw.trim().replace(/^\{\{\s*/, '').replace(/\s*\}\}$/, '').trim()
}

function formatItemValue(groupId: string, entry: RemoteGroupItem): string {
  const template = options.value.value_template
  if (!template || typeof template !== 'string') {
    return entry.value
  }
  const responseVar = normalizeTemplateToken(injectedResponseVar?.value || '') || 'response'
  const cleanValue = normalizeTemplateToken(entry.value || '')
  return template
    .replace(/\$response_var/g, responseVar)
    .replace(/\$group_id/g, groupId)
    .replace(/\$value/g, cleanValue)
    .replace(/\$label/g, entry.label || '')
}
</script>

<style scoped>
.remote-groups-box {
  width: 100%;
  border: 1px solid var(--el-border-color);
  border-radius: var(--el-border-radius-base);
  background: var(--el-fill-color-blank);
  overflow: hidden;
}

.remote-groups-box__scroll {
  overflow-y: auto;
}

.remote-groups-box__scroll :deep(.el-collapse) {
  border-top: none;
  border-bottom: none;
}

.remote-groups-box__scroll :deep(.el-collapse-item__header) {
  height: 38px;
  line-height: 38px;
  padding: 0 12px;
  background: var(--el-fill-color-light);
  border-bottom-color: var(--el-border-color-lighter);
}

.remote-groups-box__scroll :deep(.el-collapse-item__wrap) {
  border-bottom-color: var(--el-border-color-lighter);
}

.remote-groups-box__scroll :deep(.el-collapse-item:last-child .el-collapse-item__header:not(.is-active)),
.remote-groups-box__scroll :deep(.el-collapse-item:last-child .el-collapse-item__wrap) {
  border-bottom: none;
}

.remote-groups-box__scroll :deep(.el-collapse-item__content) {
  padding: 8px 10px;
}

.remote-groups-box__title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  width: 100%;
  padding-right: 8px;
  min-width: 0;
}

.remote-groups-box__name {
  font-size: 13px;
  font-weight: 500;
  color: var(--el-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.remote-groups-box__empty {
  padding: 10px 12px;
}

.remote-groups-box__items {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.remote-groups-box__item-row {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 6px 10px;
  border-radius: 4px;
  border: 1px solid var(--el-border-color-extra-light);
  background: var(--el-fill-color-lighter);
}

.remote-groups-box__item-label {
  font-size: 12px;
  font-weight: 500;
  line-height: 1.3;
  color: var(--el-text-color-primary);
}

.remote-groups-box__item-value {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 11px;
  line-height: 1.4;
  color: var(--el-text-color-secondary);
  user-select: text;
  word-break: break-all;
}
</style>
