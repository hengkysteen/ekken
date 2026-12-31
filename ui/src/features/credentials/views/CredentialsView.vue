<template>
  <AppPage title="Credentials" subtitle="Manage your API keys and sensitive credentials securely.">

    <template #header-extra>
      <el-button :icon="Refresh" :disabled="loading" @click="loadCredentials">Refresh</el-button>
      <el-button :icon="Plus" type="primary" @click="openCreate"> Create </el-button>
    </template>

    <el-alert v-if="error" :title="error" type="error" :closable="false" />

    <div v-if="credentials.length > 0" class="credentials-container">

      <div style="display: flex; gap: 12px; align-items: center; margin-bottom: 12px;">
        <el-input v-model="searchQuery" placeholder="Search ..." clearable :prefix-icon="Search"
          style="width: 240px;" />

        <el-button dashed type="danger" v-show="selectedIds.length > 0" @click="confirmMassDelete">
          Delete ({{ selectedIds.length }})
        </el-button>
      </div>

      <div class="table-container">
        <el-table stripe border size="large" :data="filteredCredentials" row-key="id" height="100%" style="width: 100%"
          @selection-change="handleSelectionChange">

          <el-table-column type="selection" width="55" align="center" />
 
          <el-table-column label="Reference" min-width="250">
            <template #default="{ row }">
              <el-space>
                <el-text type="primary">
                  {{ formatRef(row.key) }}
                </el-text>
                <el-button text class="row-copy-btn" size="small" @click="copyRef(row.key)">copy</el-button>
              </el-space>
            </template>
          </el-table-column>

          <el-table-column label="Status" align="center" width="150">
            <template #default="{ row }">
              <el-tag v-if="row.type === 'connector'" type="info" size="small" effect="light" round>
                {{ connectorProviders.has(row.meta?.provider) ? 'Linked' : 'Connector unavailable' }}
              </el-tag>
              <el-text v-else type="info" size="small">—</el-text>
            </template>
          </el-table-column>

          <el-table-column label="Tags" align="center" width="200">
            <template #default="{ row }">
              <template v-if="row.tags.length > 0">
                <el-space :size="4">
                  <el-tag disable-transitions v-for="(tag, idx) in row.tags.slice(0, 2)" :key="idx"
                    size="small" round effect="plain" type="info">
                    {{ tag }}
                  </el-tag>
                  <el-popover v-if="row.tags.length > 2" placement="top" trigger="hover" width="auto">
                    <template #reference>
                      <el-tag size="small" round effect="plain" type="info" style="cursor: pointer">
                        +{{ row.tags.length - 2 }}
                      </el-tag>
                    </template>
                    <el-space :size="4" wrap style="max-width: 200px">
                      <el-tag v-for="(tag, idx) in row.tags.slice(2)" :key="idx" size="small" round
                        effect="plain" type="info">
                        {{ tag }}
                      </el-tag>
                    </el-space>
                  </el-popover>
                </el-space>
              </template>
              <el-text v-else type="info">—</el-text>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </div>

    <el-empty :image-size="120" v-else-if="initialized && !loading" description="No credentials yet">
      <template #extra>
        <el-button type="primary" @click="openCreate">Create Your First Credential</el-button>
      </template>
    </el-empty>

    <CredentialDialog v-model="showDialog" @created="addCredential" />
  </AppPage>
</template>

<script setup lang="ts">
import { getErrorMessage } from '@shared/utils/getErrorMessage'
import { notifyError } from '@shared/utils/notifyError'
import { onMounted, ref, computed } from 'vue'
import { useEventListener } from '@vueuse/core'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus, Refresh, Search } from '@element-plus/icons-vue'
import { formatRef, normalizeTags } from '../utils/credentials'
import CredentialDialog from '../components/CredentialDialog.vue'
import { credentialsApi } from '@credentials/api'
import type { Credential } from '@credentials/api'
import AppPage from '@shared/components/AppPage.vue'

const loading = ref(false)
const initialized = ref(false)
const error = ref('')
const credentials = ref<Credential[]>([])
const connectorProviders = ref(new Set<string>())
const searchQuery = ref('')
const selectedIds = ref<string[]>([])

const showDialog = ref(false)

const normalizedCredentials = computed(() =>
  credentials.value.map(credential => ({ ...credential, tags: normalizeTags(credential.tags) }))
)

const filteredCredentials = computed(() => {
  const query = searchQuery.value.toLowerCase()
  if (!query) return normalizedCredentials.value
  return normalizedCredentials.value.filter(credential =>
    credential.name.toLowerCase().includes(query) ||
    credential.key.toLowerCase().includes(query) ||
    credential.tags.some(tag => tag.toLowerCase().includes(query))
  )
})

function handleSelectionChange(selection: Credential[]) {
  selectedIds.value = selection.map(c => c.id)
}

async function copyRef(key: string) {
  try {
    await navigator.clipboard.writeText(formatRef(key))
    ElMessage.success('Copied to clipboard')
  } catch {
    ElMessage.error('Failed to copy')
  }
}

function openCreate() {
  showDialog.value = true
}

function addCredential(item: Credential) {
  credentials.value = [item, ...credentials.value.filter(c => c.id !== item.id)]
}

async function loadCredentials() {
  loading.value = true
  error.value = ''
  try {
    const [items, connectors] = await Promise.all([credentialsApi.list(), credentialsApi.connectors()])
    credentials.value = items
    connectorProviders.value = new Set(connectors.map(connector => connector.provider))
  } catch (err) {
    error.value = getErrorMessage(err, 'Failed to load credentials')
  } finally {
    loading.value = false
    initialized.value = true
  }
}

useEventListener(window, 'connector_session_invalidated', () => void loadCredentials())

function confirmMassDelete() {
  ElMessageBox.confirm(
    `Delete ${selectedIds.value.length} selected credentials?`,
    'Delete',
    { confirmButtonText: 'Delete', type: 'warning' }
  ).then(() => deleteSelected()).catch(() => { })
}

async function deleteSelected() {
  loading.value = true
  try {
    const ids = [...selectedIds.value]
    const results = await Promise.allSettled(ids.map(id => credentialsApi.delete(id)))
    const deleted = new Set(ids.filter((_, i) => results[i]?.status === 'fulfilled'))
    credentials.value = credentials.value.filter(item => !deleted.has(item.id))
    const failure = results.find(result => result.status === 'rejected')
    if (failure) throw failure.reason
    ElMessage.success('Credentials deleted')
    selectedIds.value = []
  } catch (err) {
    notifyError(err, 'Failed to delete some credentials')
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  loadCredentials()
})
</script>

<style scoped>
.credentials-container {
  display: flex;
  flex-direction: column;
  height: 100%;
}

.table-container {
  flex: 1;
  overflow: hidden;
}

.row-copy-btn {
  opacity: 0;
  transition: all 0.2s ease;
}

:deep(.el-table__row:hover) .row-copy-btn {
  opacity: 1;
}
</style>
