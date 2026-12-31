<template>
  <el-dialog
    :model-value="modelValue"
    :title="title"
    width="400px"
    destroy-on-close
    append-to-body
    :close-on-click-modal="false"
    :close-on-press-escape="false"
    :show-close="false"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="qr-scanner-modal">
      <template v-if="status === 'Pairing'">
        <el-image v-if="qrImage" :key="qrImage" :src="qrImage" class="qr-scanner-modal__image">
          <template #placeholder>
            <div class="qr-scanner-modal__placeholder">
              <el-icon class="is-loading" :size="32" color="var(--el-color-primary)">
                <Loading />
              </el-icon>
            </div>
          </template>
        </el-image>
        <div v-else class="qr-scanner-modal__placeholder">
          <el-icon class="is-loading" :size="32" color="var(--el-color-primary)"><Loading /></el-icon>
        </div>
        <div class="qr-scanner-modal__hint">
          {{ scanHint }}
        </div>
      </template>

      <el-form v-else-if="status === 'PasswordRequired'" label-position="top" @submit.prevent="submitPassword">
        <el-form-item label="Two-step verification password">
          <el-input v-model="password" type="password" autocomplete="off" show-password />
        </el-form-item>
        <el-button type="primary" native-type="submit" :loading="passwordSubmitting" :disabled="!password || closing">
          Continue
        </el-button>
      </el-form>

      <template v-else-if="status === 'Ready'">
        <el-text v-if="account" size="large">{{ account }}</el-text>
        <el-button type="primary" :loading="confirming" :disabled="closing || !account" @click="emit('confirm')">
          Confirm Account
        </el-button>
      </template>

      <template v-else-if="status === 'Connected'">
        <el-result icon="success" title="Connected" sub-title="Returning to the credential form." />
      </template>

      <template v-else-if="status !== 'Failed'">
        <div class="qr-scanner-modal__placeholder">
          <el-icon class="is-loading" :size="32" color="var(--el-color-primary)">
            <Loading />
          </el-icon>
          <div class="qr-scanner-modal__status">Status: {{ status }}</div>
        </div>
      </template>

      <el-alert v-if="error" :title="error" type="error" show-icon :closable="false" />

      <el-space v-if="status !== 'Connected'">
        <el-button size="small" type="danger" plain :loading="closing" :disabled="confirming" @click="emit('cancel')">
          Cancel
        </el-button>
        <el-button v-if="status === 'Pairing' || status === 'Failed'" size="small" plain :disabled="closing" @click="emit('restart')">
          Reset Session
        </el-button>
      </el-space>
    </div>
  </el-dialog>
</template>

<script setup lang="ts">
import { Loading } from '@element-plus/icons-vue'
import { ref, watch } from 'vue'

const props = withDefaults(defineProps<{
  modelValue: boolean
  title?: string
  qrImage: string
  status: string
  error?: string
  closing?: boolean
  passwordSubmitting?: boolean
  scanHint?: string
  account?: string
  confirming?: boolean
}>(), {
  title: 'Scan QR Code',
  error: '',
  closing: false,
  scanHint: 'Scan this QR code with the connector app.',
})

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'cancel'): void
  (e: 'restart'): void
  (e: 'confirm'): void
  (e: 'submit-password', password: string): void
}>()

const password = ref('')
watch(() => [props.modelValue, props.status], () => { password.value = '' })

function submitPassword() {
  if (!password.value || props.passwordSubmitting || props.closing) return
  emit('submit-password', password.value)
  password.value = ''
}
</script>

<style scoped>
.qr-scanner-modal {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 16px;
  padding: 10px 0;
  text-align: center;
}

.qr-scanner-modal__image {
  width: 200px;
  height: 200px;
  border: 1px solid var(--el-border-color);
  padding: 6px;
  border-radius: 8px;
  background: white;
}

.qr-scanner-modal__placeholder {
  width: 200px;
  height: 200px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  background-color: var(--el-fill-color-light);
  border-radius: 8px;
}

.qr-scanner-modal__hint,
.qr-scanner-modal__status {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  line-height: 1.4;
}

.qr-scanner-modal__status {
  margin-top: 12px;
}
</style>
