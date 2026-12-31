<template>
  <AppPage title="Plugins" subtitle="Manage and monitor the status of installed plugins and their node types."
    scrollable>
    <template #header-extra>
      <el-button :icon="Cloudy" @click="$router.push({ name: 'plugins-hub' })"> Hub </el-button>
    </template>
    <el-alert v-if="error" :title="error" type="error" :closable="false" style="margin-bottom: 20px;" />
    <div v-loading="loading" class="plugin-list-container">
      <el-table v-if="plugins.length > 0" :data="plugins" style="width: 100%" class="plugin-table" :row-class-name="getRowClass">
        <el-table-column label="Plugin Name" min-width="100">
          <template #default="{ row }">
            <div class="plugin-identity">
              <el-image style="width: 18px; height: 18px" :src="row.icon">
              </el-image>
              <span class="plugin-label">
                {{ row.id }}
              </span>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="Source">
          <template #default="{ row }">
            {{ row.manifest.source }}
          </template>
        </el-table-column>
        <el-table-column label="Kind">
          <template #default="{ row }">
            {{ row.manifest.kind }}
          </template>
        </el-table-column>
        <el-table-column label="Status" align="center">
          <template #default="{ row }">
            <el-tag :type="statusTagType(row.status)" effect="light" size="small" round disable-transitions>
              {{ row.status }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="Actions" width="200" align="center">
          <template #default="{ row }">
            <el-switch
              :model-value="row.is_enabled"
              @change="(val: boolean | string | number) => handleAction(row, val ? 'enable' : 'disable')"
            />
          </template>
        </el-table-column>
      </el-table>
      <el-empty v-else-if="initialized && !loading" :image-size="120" description="No plugins found" />
    </div>
  </AppPage>
</template>
<script setup lang="ts">
import { getErrorMessage } from '@shared/utils/getErrorMessage'
import { notifyError } from '@shared/utils/notifyError'
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Cloudy, } from '@element-plus/icons-vue'
import { pluginsApi as api } from '@plugins/api'
import type { PluginSummary } from '@plugins/api'
import AppPage from '@shared/components/AppPage.vue'
const loading = ref(false)
const initialized = ref(false)
const error = ref('')
const plugins = ref<PluginSummary[]>([])

const getRowClass = ({ row }: { row: PluginSummary }) => {
  return row.status === 'disabled' ? 'is-disabled-row' : ''
}

const statusTagType = (status: string): 'success' | 'danger' | 'info' | 'warning' => {
  if (status === 'enabled') return 'success'
  if (status === 'error') return 'danger'
  return 'info'
}

async function loadPlugins() {
  loading.value = true
  error.value = ''
  try {
    plugins.value = await api.getPlugins()
  } catch (err) {
    error.value = getErrorMessage(err, 'Failed to load plugins')
  } finally {
    loading.value = false
    initialized.value = true
  }
}
const handleAction = async (row: PluginSummary, action: string) => {
  try {
    await api.managePlugin(row.id, action)
    ElMessage.success(`Plugin ${action}d successfully.`)
    loadPlugins() // Refresh list
  } catch (err) {
    notifyError(err, `Failed to ${action} plugin`)
  }
}
onMounted(() => {
  loadPlugins()
})
</script>
<style scoped>
.plugin-list-container {
  min-height: 200px;
}

.plugin-identity {
  display: flex;
  align-items: center;
  gap: 10px;
}

.plugin-label {
  font-weight: 500;
}

/* Styles for disabled rows */
:deep(.is-disabled-row) {
  opacity: 0.5;
  filter: grayscale(100%);
  color: var(--el-text-color-disabled);
}

:deep(.is-disabled-row) .el-image {
  opacity: 0.5;
}
</style>
