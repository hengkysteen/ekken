<template>
  <Controls :show-fit-view="true">
    <template #control-zoom-in>
      <el-tooltip content="Zoom In" placement="top">
        <ControlButton class="vue-flow__controls-zoomin" :disabled="maxZoomReached" @click="zoomIn()">
          <el-icon><Plus /></el-icon>
        </ControlButton>
      </el-tooltip>
    </template>
    <template #control-zoom-out>
      <el-tooltip content="Zoom Out" placement="top">
        <ControlButton class="vue-flow__controls-zoomout" :disabled="minZoomReached" @click="zoomOut()">
          <el-icon><Minus /></el-icon>
        </ControlButton>
      </el-tooltip>
    </template>
    <template #control-fit-view>
      <el-tooltip content="Fit View" placement="top">
        <ControlButton class="vue-flow__controls-fitview" @click="fitView({ padding: 0.3, maxZoom: 0.5 })">
          <el-icon><FullScreen /></el-icon>
        </ControlButton>
      </el-tooltip>
    </template>
    <template #control-interactive>
      <el-tooltip :content="isInteractive ? 'Lock Canvas' : 'Unlock Canvas'" placement="top">
        <ControlButton class="vue-flow__controls-interactive" @click="setInteractive(!isInteractive)">
          <el-icon>
            <Unlock v-if="isInteractive" />
            <Lock v-else />
          </el-icon>
        </ControlButton>
      </el-tooltip>
    </template>
    <el-tooltip :content="showMinimap ? 'Hide Map' : 'Show Map'" placement="top">
      <ControlButton @click="showMinimap = !showMinimap" :class="{ 'active-map': showMinimap }">
        <el-icon>
          <MapLocation />
        </el-icon>
      </ControlButton>
    </el-tooltip>
  </Controls>
  <MiniMap v-if="showMinimap" pannable zoomable />
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useVueFlow } from '@vue-flow/core'
import { Controls, ControlButton } from '@vue-flow/controls'
import { MiniMap } from '@vue-flow/minimap'
import { FullScreen, Lock, MapLocation, Minus, Plus, Unlock } from '@element-plus/icons-vue'

import '@vue-flow/controls/dist/style.css'
import '@vue-flow/minimap/dist/style.css'

const {
  viewport, zoomIn, zoomOut, fitView, setInteractive,
  nodesDraggable, nodesConnectable, elementsSelectable, minZoom, maxZoom,
} = useVueFlow()

const showMinimap = ref(false)
const isInteractive = computed(() => nodesDraggable.value || nodesConnectable.value || elementsSelectable.value)
const minZoomReached = computed(() => viewport.value.zoom <= minZoom.value)
const maxZoomReached = computed(() => viewport.value.zoom >= maxZoom.value)
</script>

<style>
.flow-canvas .vue-flow__controls {
  bottom: 16px;
  left: 16px;
  display: flex;
  gap: 8px;
}

.flow-canvas .vue-flow__controls-button {
  background: var(--el-bg-color);
  border: 1px solid var(--el-border-color);
  color: var(--el-text-color-regular);
  fill: currentColor;
  transition: all 0.2s;
  display: flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border-radius: 4px;
}

.flow-canvas .vue-flow__controls-button:hover {
  background-color: var(--el-fill-color-light);
  border-color: var(--el-color-primary);
  color: var(--el-color-primary);
}

.flow-canvas .vue-flow__controls-button.active-map {
  color: var(--el-color-primary);
  background-color: var(--el-color-primary-light-9);
  border-color: var(--el-color-primary);
}

.flow-canvas .vue-flow__minimap {
  background: var(--el-bg-color);
  border: 1px solid var(--el-border-color);
  bottom: 60px;
  left: 16px;
  right: auto;
  border-radius: 8px;
  box-shadow: var(--el-box-shadow-light);
}
</style>
