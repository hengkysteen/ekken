<template>
  <BaseEdge :id="id" :style="style" :path="edgePath" :marker-end="markerEnd" />
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { BaseEdge, Position, getSmoothStepPath, useVueFlow, type EdgeProps } from '@vue-flow/core'

const props = defineProps<EdgeProps>()
const { getNodes } = useVueFlow()

const LOOP_OFFSET_X = 32
const LOOP_CLEARANCE_Y = 36
const DEFAULT_NODE_WIDTH = 240
const DEFAULT_NODE_HEIGHT = 140
const CORNER_RADIUS = 12

function buildLoopbackPath(
  sourceX: number,
  sourceY: number,
  targetX: number,
  targetY: number,
  laneY: number
): string {
  const rightX = sourceX + LOOP_OFFSET_X
  const leftX = targetX - LOOP_OFFSET_X
  const r = Math.max(
    0,
    Math.min(
      CORNER_RADIUS,
      Math.abs(laneY - sourceY) / 2,
      Math.abs(laneY - targetY) / 2,
      (rightX - leftX) / 2,
      LOOP_OFFSET_X / 2
    )
  )

  return [
    `M ${sourceX} ${sourceY}`,
    `L ${rightX - r} ${sourceY}`,
    `Q ${rightX} ${sourceY} ${rightX} ${sourceY + r}`,
    `L ${rightX} ${laneY - r}`,
    `Q ${rightX} ${laneY} ${rightX - r} ${laneY}`,
    `L ${leftX + r} ${laneY}`,
    `Q ${leftX} ${laneY} ${leftX} ${laneY - r}`,
    `L ${leftX} ${targetY + r}`,
    `Q ${leftX} ${targetY} ${leftX + r} ${targetY}`,
    `L ${targetX} ${targetY}`
  ].join(' ')
}

const edgePath = computed(() => {
  const { sourceX, sourceY, targetX, targetY, sourcePosition, targetPosition } = props

  // Normal forward connection or non-right handle (e.g., bottom error handle):
  // use Vue Flow's smoothstep path so bottom outputs route cleanly without horizontal loopback.
  if (sourcePosition !== Position.Right || sourceX <= targetX + 10) {
    const [path] = getSmoothStepPath({
      sourceX,
      sourceY,
      sourcePosition,
      targetX,
      targetY,
      targetPosition,
      borderRadius: CORNER_RADIUS
    })
    return path
  }

  // Backward / loopback connection: route cleanly underneath all cards in the horizontal span.
  const minX = targetX - LOOP_OFFSET_X - 20
  const maxX = sourceX + LOOP_OFFSET_X + 20
  let maxBottomY = Math.max(sourceY, targetY)

  for (const node of getNodes.value) {
    const nx = node.computedPosition?.x ?? node.position.x
    const ny = node.computedPosition?.y ?? node.position.y
    const nw = node.dimensions?.width || DEFAULT_NODE_WIDTH
    const nh = node.dimensions?.height || DEFAULT_NODE_HEIGHT

    if (nx + nw >= minX && nx <= maxX) {
      const bottom = ny + nh
      if (bottom > maxBottomY) {
        maxBottomY = bottom
      }
    }
  }

  const laneY = maxBottomY + LOOP_CLEARANCE_Y
  return buildLoopbackPath(sourceX, sourceY, targetX, targetY, laneY)
})
</script>
