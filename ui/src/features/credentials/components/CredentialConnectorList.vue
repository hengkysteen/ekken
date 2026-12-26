<template>
  <div class="connector-list">
    <el-skeleton v-if="loading" :rows="2" animated />

    <el-empty v-else-if="!connectors.length" description="No connectors available" :image-size="80" />

    <el-card
      v-for="connector in connectors"
      v-else
      :key="connector.provider"
      shadow="never"
      class="connector-card"
      :class="{ 'is-disabled': connector.connection_type !== 'qr_code' }"
      @click="emit('select', connector)"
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
          <el-tag v-if="connectedProvider === connector.provider" type="success" size="small" round>
            Connected
          </el-tag>
          <el-icon color="var(--el-text-color-placeholder)"><ArrowRight /></el-icon>
        </div>
      </div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ArrowRight } from '@element-plus/icons-vue'
import type { ConnectorSchema } from '@credentials/api'

defineProps<{ connectors: ConnectorSchema[]; loading: boolean; connectedProvider?: string }>()
const emit = defineEmits<{ select: [connector: ConnectorSchema] }>()

function connectorInitial(name: string) {
  return name.trim().charAt(0).toUpperCase() || '?'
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
