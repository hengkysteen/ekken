<template>
  <el-dialog :model-value="modelValue" @update:model-value="closeDialog()" title="New Credential" width="540px" destroy-on-close>
    <el-tabs
      :model-value="form.type"
      :class="{ 'single-tab': connectors.length === 0 }"
      style="margin-top: -10px;"
      @tab-change="handleTabChange"
    >
      <el-tab-pane label="Generic API Key" name="generic">
        <el-form :model="form" label-position="top" style="margin-top: 12px;">
          <el-row :gutter="12">
            <el-col :span="14">
              <el-form-item label="Name" required>
                <el-input v-model="form.name" placeholder="Name (e.g. My API Key)" clearable @input="onNameInput" />
              </el-form-item>
            </el-col>
            <el-col :span="10">
              <CredentialTagsEditor v-model="form.tags" />
            </el-col>
          </el-row>

          <el-form-item label="Reference" class="reference-field">
            <el-text size="small" type="primary" strong>
              {{ formatRef(form.key) }}
            </el-text>
          </el-form-item>

          <el-form-item label="Value" required>
            <el-input v-model="form.value" type="password" show-password placeholder="Enter secret value" clearable />
            <el-text size="small" type="info">Once saved, this value will never be shown again.</el-text>
          </el-form-item>
        </el-form>
      </el-tab-pane>

      <el-tab-pane v-if="connectors.length > 0" label="App Connector" name="connector">
        <el-form :model="form" label-position="top" style="margin-top: 12px;">
          <el-row :gutter="12">
            <el-col :span="14">
              <el-form-item label="Name" required>
                <el-input v-model="form.name" placeholder="Name (e.g. Team Connector)" clearable @input="onNameInput" />
              </el-form-item>
            </el-col>
            <el-col :span="10">
              <CredentialTagsEditor v-model="form.tags" />
            </el-col>
          </el-row>

          <el-form-item label="Reference" class="reference-field">
            <el-text size="small" type="primary" strong>
              {{ formatRef(form.key) }}
            </el-text>
          </el-form-item>

          <el-form-item label="Select Service & Connect" required>
            <CredentialConnectorList :connectors="connectors" :loading="connectorsLoading"
              :connected-provider="form.value ? form.meta?.provider : undefined" @select="openConnector" />
          </el-form-item>
        </el-form>
      </el-tab-pane>
    </el-tabs>

    <template #footer>
      <el-button :disabled="saving" @click="closeDialog()">Cancel</el-button>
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
    :password-submitting="qrConnection?.passwordSubmitting.value"
    :scan-hint="selectedConnector?.scan_hint"
    :account="qrConnection?.account.value"
    :confirming="qrConnection?.confirming.value"
    :closing="qrClosing"
    @cancel="cancelPairing"
    @restart="restartPairing"
    @confirm="qrConnection?.confirmPairing()"
    @submit-password="qrConnection?.submitPassword($event)"
  />
</template>

<script setup lang="ts">
import { notifyError } from '@shared/utils/notifyError'
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { ElMessage, type TabPaneName } from 'element-plus'
import CredentialTagsEditor from './CredentialTagsEditor.vue'
import CredentialConnectorList from './CredentialConnectorList.vue'
import { credentialsApi, type ConnectorSchema, type Credential } from '@credentials/api'
import { useQRConnection } from '@shared/composables/useQRConnection'
import QRScannerModal from './QRScannerModal.vue'
import { formatRef, sanitizeTagInput } from '../utils/credentials'

const props = defineProps<{
  modelValue: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'created', item: Credential): void
}>()

const saving = ref(false)
const connectorsLoading = ref(false)
const connectors = ref<ConnectorSchema[]>([])
const selectedConnector = ref<ConnectorSchema | null>(null)
const showQRDialog = ref(false)
const qrClosing = ref(false)
const qrConnection = shallowRef<ReturnType<typeof useQRConnection> | null>(null)
let closeQRTimeout: number | null = null
let generatedName = ''

const form = ref<{
  name: string
  key: string
  value: string
  type: 'generic' | 'connector'
  meta: { provider?: string; session_id?: string }
  tags: string[]
}>({
  name: '',
  key: 'cred.',
  value: '',
  type: 'generic',
  meta: {},
  tags: [],
})

const connectionStatus = computed(() => qrConnection.value?.status.value || 'Disconnected')
const connectionQrImage = computed(() => qrConnection.value?.qrImage.value || '')
const connectionError = computed(() => qrConnection.value?.error.value || '')

onBeforeUnmount(() => { void cleanupPairing(saving.value) })

function onNameInput() {
  const name = sanitizeTagInput(form.value.name.trim())
  const provider = selectedConnector.value?.provider
  form.value.key = form.value.type === 'connector' && provider
    ? `cred.${provider}.${name.toLowerCase()}`
    : `cred.${name}`
}

async function loadConnectors() {
  connectorsLoading.value = true
  try {
    connectors.value = await credentialsApi.connectors()
  } catch (err) {
    notifyError(err, 'Failed to load connectors')
  } finally {
    connectorsLoading.value = false
  }
}

async function resetForm() {
  generatedName = ''
  form.value = { name: '', key: 'cred.', value: '', type: 'generic', meta: {}, tags: [] }
  await cleanupPairing()
}

watch(() => props.modelValue, async (val) => {
  if (!val) return
  await resetForm()
  await loadConnectors()
})

watch(connectionStatus, (status) => {
  if (status !== 'Connected' || form.value.type !== 'connector' ||
      !qrConnection.value || !selectedConnector.value) return

  const sessionID = qrConnection.value.sessionID.value
  form.value.value = sessionID
  form.value.meta = {
    provider: selectedConnector.value.provider,
    session_id: sessionID,
  }

  if (!form.value.name.trim() || form.value.name === generatedName) {
    const suffix = sessionID.slice(-6)
    generatedName = `${selectedConnector.value.name} ${suffix}`
    form.value.name = generatedName
    form.value.key = `cred.${selectedConnector.value.provider}.${suffix}`
  } else {
    onNameInput()
  }

  ElMessage.success(`${selectedConnector.value.name} connected successfully`)

  if (closeQRTimeout) window.clearTimeout(closeQRTimeout)
  closeQRTimeout = window.setTimeout(() => {
    showQRDialog.value = false
  }, 1200)
})

async function closeDialog(preserveConnected = false) {
  if (saving.value && !preserveConnected) return
  await cleanupPairing(preserveConnected)
  emit('update:modelValue', false)
}

async function handleTabChange(tabName: TabPaneName) {
  if (saving.value) return
  if (tabName !== 'generic' && tabName !== 'connector') return
  form.value.type = tabName
  form.value.meta = {}
  form.value.value = ''
  form.value.name = ''
  generatedName = ''
  form.value.key = 'cred.'
  form.value.tags = []
  await cleanupPairing()
}

async function openConnector(connector: ConnectorSchema) {
  if (saving.value) return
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
    startUrl: connector.start_url,
    passwordUrl: connector.password_url,
    confirmUrl: connector.confirm_url,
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
  if (!form.value.name.trim()) return ElMessage.warning('Name is required')
  if (!form.value.key.trim()) return ElMessage.warning('Key is required')
  if (!form.value.value.trim()) return ElMessage.warning('Value is required')

  saving.value = true
  try {
    const item = await credentialsApi.create({
      name: form.value.name,
      key: form.value.key,
      value: form.value.value,
      type: form.value.type,
      meta: form.value.meta,
      tags: form.value.tags,
    })
    ElMessage.success('Credential created')
    await closeDialog(true)
    emit('created', item)
  } catch (err) {
    notifyError(err, 'Failed to save credential')
  } finally {
    saving.value = false
  }
}

async function cleanupPairing(preserveConnected = false) {
  if (closeQRTimeout) {
    window.clearTimeout(closeQRTimeout)
    closeQRTimeout = null
  }
  const connection = qrConnection.value
  try {
    await connection?.cancelPairing(preserveConnected)
  } catch (err) {
    notifyError(err, 'Failed to cancel connector pairing')
  }
  if (qrConnection.value !== connection) return
  qrConnection.value = null
  selectedConnector.value = null
  showQRDialog.value = false
}
</script>

<style scoped>
.single-tab :deep(.el-tabs__header) {
  display: none;
}

.reference-field {
  margin-bottom: 16px;
}

.reference-field :deep(.el-form-item__label) {
  margin-bottom: 2px;
  line-height: 1.2;
}

.reference-field :deep(.el-form-item__content) {
  line-height: 1.4;
  min-height: auto;
}
</style>
