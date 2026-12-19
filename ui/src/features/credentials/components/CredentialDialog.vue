<template>
  <el-dialog :model-value="modelValue" @update:model-value="closeDialog" title="New Credential" width="480px" destroy-on-close>
    <el-tabs v-model="form.type" @tab-change="handleTabChange" style="margin-top: -10px;">
      <el-tab-pane label="Generic API Key" name="generic">
        <el-form :model="form" label-position="top" style="margin-top: 12px;">
          <el-form-item label="Name" required>
            <el-input v-model="form.name" placeholder="Name (e.g. My API Key)" clearable @input="onNameInput" />
          </el-form-item>

          <el-form-item label="Reference">
            <el-text size="small" type="primary" strong>
              {{ formatRef(form.key || 'KEY_NAME') }}
            </el-text>
          </el-form-item>

          <el-form-item label="Value" required>
            <el-input v-model="form.value" type="password" show-password placeholder="Enter secret value" clearable />
            <el-text size="small" type="info">Once saved, this value will never be shown again.</el-text>
          </el-form-item>

          <el-form-item label="Tags">
            <el-space direction="vertical" fill :size="8">
              <el-space v-if="form.tags.length" :size="4" wrap>
                <el-tag v-for="(tag, idx) in form.tags" :key="idx" closable size="small" @close="removeTag(tag)">{{ tag }}</el-tag>
              </el-space>
              <el-input v-model="tagInput" placeholder="tags" @keydown.enter.prevent="addTag" @input="onTagInput">
                <template #append>
                  <el-button @click="addTag" :disabled="!tagInput.trim()">Add</el-button>
                </template>
              </el-input>
            </el-space>
          </el-form-item>
        </el-form>
      </el-tab-pane>

      <el-tab-pane label="App Connector" name="connector">
        <el-form :model="form" label-position="top" style="margin-top: 12px;">
          <el-form-item label="Name" required>
            <el-input v-model="form.name" placeholder="Name (e.g. Team Connector)" clearable @input="onNameInput" />
          </el-form-item>

          <el-form-item label="Reference">
            <el-text size="small" type="primary" strong>
              {{ formatRef(form.key || 'KEY_NAME') }}
            </el-text>
          </el-form-item>

          <el-form-item label="Select Service & Connect" required>
            <div class="connector-list">
              <el-skeleton v-if="connectorsLoading" :rows="2" animated />

              <el-empty v-else-if="!connectors.length" description="No connectors available" :image-size="80" />

              <el-card
                v-for="connector in connectors"
                v-else
                :key="connector.provider"
                shadow="never"
                class="connector-card"
                :class="{ 'is-disabled': connector.connection_type !== 'qr_code' }"
                @click="openConnector(connector)"
              >
                <div class="connector-card__row">
                  <div class="connector-card__avatar">
                    <img v-if="connector.icon" :src="connector.icon" :alt="connector.name" />
                    <span v-else>{{ connectorInitial(connector.name) }}</span>
                  </div>
                  <div class="connector-card__info">
                    <div class="connector-card__name">{{ connector.name }}</div>
                    <div class="connector-card__description">{{ connector.description }}</div>
                  </div>
                  <div class="connector-card__action">
                    <el-tag v-if="form.value && form.meta?.provider === connector.provider" type="success" size="small" round>
                      Connected
                    </el-tag>
                    <el-icon color="var(--el-text-color-placeholder)"><ArrowRight /></el-icon>
                  </div>
                </div>
              </el-card>
            </div>
          </el-form-item>

          <el-form-item label="Tags">
            <el-space direction="vertical" fill :size="8">
              <el-space v-if="form.tags.length" :size="4" wrap>
                <el-tag v-for="(tag, idx) in form.tags" :key="idx" closable size="small" @close="removeTag(tag)">{{ tag }}</el-tag>
              </el-space>
              <el-input v-model="tagInput" placeholder="tags" @keydown.enter.prevent="addTag" @input="onTagInput">
                <template #append>
                  <el-button @click="addTag" :disabled="!tagInput.trim()">Add</el-button>
                </template>
              </el-input>
            </el-space>
          </el-form-item>
        </el-form>
      </el-tab-pane>
    </el-tabs>

    <template #footer>
      <el-button @click="closeDialog">Cancel</el-button>
      <el-button type="primary" :loading="saving" :disabled="form.type === 'connector' && !form.value" @click="saveCredential">
        Create
      </el-button>
    </template>
  </el-dialog>

  <QRScannerModal
    v-model="showQRDialog"
    :title="selectedConnector ? `Scan ${selectedConnector.name} QR Code` : 'Scan QR Code'"
    :qr-image="connectionQrImage"
    :status="connectionStatus"
    :error="connectionError"
    :closing="qrClosing"
    @cancel="cancelPairing"
    @restart="restartPairing"
  />
</template>

<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { ArrowRight } from '@element-plus/icons-vue'
import { credentialsApi, type ConnectorSchema } from '@credentials/api'
import { useQRConnection } from '@shared/composables/useQRConnection'
import QRScannerModal from './QRScannerModal.vue'

const props = defineProps<{
  modelValue: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'created'): void
}>()

const saving = ref(false)
const connectorsLoading = ref(false)
const connectors = ref<ConnectorSchema[]>([])
const selectedConnector = ref<ConnectorSchema | null>(null)
const showQRDialog = ref(false)
const qrClosing = ref(false)
const tagInput = ref('')
const qrConnection = shallowRef<ReturnType<typeof useQRConnection> | null>(null)
let closeQRTimeout: number | null = null

const form = ref({
  name: '',
  key: '',
  value: '',
  type: 'generic',
  meta: {} as Record<string, any>,
  tags: [] as string[],
})

const connectionStatus = computed(() => qrConnection.value?.status.value || 'Disconnected')
const connectionQrImage = computed(() => qrConnection.value?.qrImage.value || '')
const connectionError = computed(() => qrConnection.value?.error.value || '')

function formatRef(key: string): string {
  if (!key || key === 'cred.') return '{{ cred.KEY_NAME }}'
  return `{{ ${key} }}`
}

function onNameInput() {
  const base = form.value.name
    .trim()
    .toUpperCase()
    .replace(/\s+/g, '_')
    .replace(/[^A-Z0-9_]/g, '')

  form.value.key = `cred.${base}`
}

function onTagInput() {
  tagInput.value = tagInput.value
    .toUpperCase()
    .replace(/\s+/g, '_')
    .replace(/[^A-Z0-9_]/g, '')
}

function addTag() {
  const tag = tagInput.value.trim()
  if (!tag || form.value.tags.includes(tag)) return
  form.value.tags = [...form.value.tags, tag]
  tagInput.value = ''
}

function removeTag(tag: string) {
  form.value.tags = form.value.tags.filter(t => t !== tag)
}

function connectorInitial(name: string) {
  return name.trim().charAt(0).toUpperCase() || '?'
}

async function loadConnectors() {
  connectorsLoading.value = true
  try {
    connectors.value = await credentialsApi.connectors()
  } catch (err: any) {
    ElMessage.error(err.message || 'Failed to load connectors')
  } finally {
    connectorsLoading.value = false
  }
}

async function resetForm() {
  tagInput.value = ''
  form.value = { name: '', key: 'cred.', value: '', type: 'generic', meta: {}, tags: [] }
  await cleanupPairing()
}

watch(() => props.modelValue, (val) => {
  if (val) {
    void resetForm()
    void loadConnectors()
  }
})

watch(connectionStatus, (status) => {
  if (status !== 'Connected' || !qrConnection.value || !selectedConnector.value) return

  const sessionID = qrConnection.value.sessionID.value
  form.value.type = 'connector'
  form.value.value = sessionID
  form.value.meta = {
    provider: selectedConnector.value.provider,
    session_id: sessionID,
  }

  if (!form.value.name.trim()) {
    form.value.name = `${selectedConnector.value.name} - ${sessionID}`
    onNameInput()
  }

  ElMessage.success(`${selectedConnector.value.name} connected successfully`)

  if (closeQRTimeout) window.clearTimeout(closeQRTimeout)
  closeQRTimeout = window.setTimeout(() => {
    showQRDialog.value = false
  }, 1200)
})

async function closeDialog() {
  await cleanupPairing()
  emit('update:modelValue', false)
}

async function handleTabChange(tabName: any) {
  await cleanupPairing()
  form.value.type = tabName
  form.value.meta = {}
  form.value.value = ''
  form.value.name = ''
  form.value.key = 'cred.'
}

async function openConnector(connector: ConnectorSchema) {
  if (connector.connection_type !== 'qr_code') {
    ElMessage.info('This connection type is not available yet')
    return
  }
  if (!connector.qr_url || !connector.status_poll_url) {
    ElMessage.error('Connector QR metadata is incomplete')
    return
  }

  await cleanupPairing()
  selectedConnector.value = connector
  form.value.type = 'connector'
  form.value.meta = { provider: connector.provider }
  form.value.value = ''
  qrConnection.value = useQRConnection({
    qrUrl: connector.qr_url,
    statusPollUrl: connector.status_poll_url,
    onCancel: (sessionID) => credentialsApi.onConnectorCancel({
      provider: connector.provider,
      session_id: sessionID,
    }).then(() => undefined),
  })
  showQRDialog.value = true
  await qrConnection.value.startPairing()
}

async function restartPairing() {
  if (!selectedConnector.value) return
  await openConnector(selectedConnector.value)
}

async function cancelPairing() {
  qrClosing.value = true
  await cleanupPairing()
  qrClosing.value = false
}

async function saveCredential() {
  addTag()

  if (!form.value.name.trim()) return ElMessage.warning('Name is required')
  if (!form.value.key.trim()) return ElMessage.warning('Key is required')
  if (!form.value.value.trim()) return ElMessage.warning('Value is required')

  saving.value = true
  try {
    await credentialsApi.create({
      name: form.value.name,
      key: form.value.key,
      value: form.value.value,
      type: form.value.type,
      meta: form.value.meta,
      tags: form.value.tags,
    })
    ElMessage.success('Credential created')
    closeDialog()
    emit('created')
  } catch (err: any) {
    ElMessage.error(err.message || 'Failed to save credential')
  } finally {
    saving.value = false
  }
}

async function cleanupPairing(options: { closeDialog?: boolean } = {}) {
  if (closeQRTimeout) {
    window.clearTimeout(closeQRTimeout)
    closeQRTimeout = null
  }
  await qrConnection.value?.cancelPairing()
  qrConnection.value = null
  selectedConnector.value = null
  if (options.closeDialog !== false) {
    showQRDialog.value = false
  }
}
</script>

<style scoped>
.connector-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  width: 100%;
}

.connector-card {
  cursor: pointer;
  border-radius: 12px;
}

.connector-card :deep(.el-card__body) {
  padding: 10px 14px;
}

.connector-card.is-disabled {
  cursor: not-allowed;
  opacity: 0.6;
  background-color: var(--el-fill-color-light);
}

.connector-card__row {
  display: flex;
  align-items: center;
  gap: 12px;
}

.connector-card__avatar {
  width: 34px;
  height: 34px;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 6px;
  background-color: var(--el-fill-color-light);
  color: var(--el-text-color-primary);
  font-weight: 700;
  font-size: 13px;
  border-radius: 10px;
}

.connector-card__avatar img {
  width: 100%;
  height: 100%;
  object-fit: contain;
  display: block;
}

.connector-card__info {
  flex: 1;
  min-width: 0;
}

.connector-card__name {
  font-weight: 600;
  font-size: 14px;
  text-align: left;
  line-height: 1.3;
}

.connector-card__description {
  margin-top: 3px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
  text-align: left;
  line-height: 1.3;
}

.connector-card__action {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}
</style>
