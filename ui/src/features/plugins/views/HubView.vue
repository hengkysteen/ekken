<template>
  <AppPage title="Plugin Hub" subtitle="Browse registry plugins and manage remote installs." scrollable>
    <template #header-extra>
      <el-button @click="$router.push({ name: 'plugins' })">Back to Plugins</el-button>
    </template>

    <div class="hub-container">
      <el-alert
        v-if="registry?.message"
        :title="registry.message"
        type="info"
        :closable="false"
        show-icon
        class="hub-banner"
      />

      <el-alert
        v-if="error"
        :title="error"
        type="error"
        :closable="false"
        show-icon
        class="hub-banner"
      />

      <div class="hub-toolbar">
        <el-input
          v-model="searchQuery"
          placeholder="Search plugins by name, tag, or id..."
          clearable
          class="hub-search"
        >
          <template #prefix>
            <el-icon><Search /></el-icon>
          </template>
        </el-input>
        <el-select v-model="kindFilter" placeholder="All Kinds" clearable class="hub-filter">
          <el-option label="All Kinds" value="" />
          <el-option label="Node" value="node" />
        </el-select>
      </div>

      <div v-loading="loading" class="hub-content">
        <el-empty
          v-if="initialized && !loading && filteredPlugins.length === 0"
          :image-size="120"
          description="No plugins found matching your criteria."
        />

        <div v-else class="plugin-grid">
          <HubPluginCard v-for="item in filteredPlugins" :key="item.id" :item="item"
            :task="installTasks.get(item.id)" :installing="isInstalling(item.id)"
            :status-error="statusErrors.get(item.id)" :busy="actions.has(item.id)"
            @install="installPlugin(item.id)" @stop="stopInstall(item.id)" @uninstall="uninstallPlugin(item.id)" />
        </div>
      </div>
    </div>
  </AppPage>
</template>

<script setup lang="ts">
import { getErrorMessage } from '@shared/utils/getErrorMessage'
import { notifyError } from '@shared/utils/notifyError'
import { computed, onMounted, ref } from 'vue'
import { Search } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { pluginsApi as api } from '@plugins/api'
import type { RegistryResponse } from '@plugins/api'
import { usePluginInstalls } from '../composables/usePluginInstalls'
import { normalizeRegistryPlugin } from '../utils/registryPlugin'
import HubPluginCard from '../components/HubPluginCard.vue'
import AppPage from '@shared/components/AppPage.vue'

const loading = ref(false)
const initialized = ref(false)
const error = ref('')
const registry = ref<RegistryResponse | null>(null)
const searchQuery = ref('')
const kindFilter = ref('')
let registryRequest = 0
const { installTasks, statusErrors, actions, installPlugin, stopInstall, isInstalling } = usePluginInstalls(fetchRegistry)

const plugins = computed(() => registry.value?.plugins.map(normalizeRegistryPlugin) ?? [])

const filteredPlugins = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return plugins.value.filter(plugin => {
    const matchesSearch = !q
      || plugin.name.toLowerCase().includes(q)
      || plugin.id.toLowerCase().includes(q)
      || plugin.tags.some(tag => tag.toLowerCase().includes(q))
    const matchesKind = kindFilter.value ? plugin.kind === kindFilter.value : true
    return matchesSearch && matchesKind
  })
})

async function fetchRegistry() {
  const request = ++registryRequest
  loading.value = true
  error.value = ''
  try {
    const result = await api.getRegistry()
    if (request === registryRequest) registry.value = result
  } catch (err) {
    if (request === registryRequest) error.value = getErrorMessage(err, 'Failed to load registry')
  } finally {
    if (request === registryRequest) {
      loading.value = false
      initialized.value = true
    }
  }
}

async function uninstallPlugin(id: string) {
  try {
    await ElMessageBox.confirm('Uninstall this plugin?', 'Uninstall', { type: 'warning' })
    await api.uninstallPlugin(id)
    ElMessage.success(`Plugin uninstalled: ${id}`)
    await fetchRegistry()
  } catch (err) {
    if (err === 'cancel') return
    notifyError(err, 'Failed to uninstall plugin')
  }
}

onMounted(fetchRegistry)
</script>

<style scoped>
.hub-banner {
  margin-bottom: 16px;
  border-radius: 10px;
}

.hub-toolbar {
  display: flex;
  gap: 12px;
  margin-bottom: 20px;
}

.hub-search {
  flex: 1;
}

.hub-filter {
  width: 180px;
}

.hub-content {
  min-height: 280px;
}

.plugin-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
  gap: 16px;
}
</style>
