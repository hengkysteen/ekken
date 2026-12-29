<template>
  <BaseEdge :id="id" :style="style" :path="edgePath" :marker-end="markerEnd" />
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { BaseEdge, Position, getSmoothStepPath, useVueFlow, type EdgeProps } from '@vue-flow/core'
import { findLoopbackLane } from '../utils/loopbackLane'

const props = defineProps<EdgeProps>()
const { getNodes } = useVueFlow()

const LOOP_OFFSET_X = 32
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
  const sourceDirection = Math.sign(laneY - sourceY)
  const targetDirection = Math.sign(laneY - targetY)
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
    `Q ${rightX} ${sourceY} ${rightX} ${sourceY + sourceDirection * r}`,
    `L ${rightX} ${laneY - sourceDirection * r}`,
    `Q ${rightX} ${laneY} ${rightX - r} ${laneY}`,
    `L ${leftX + r} ${laneY}`,
    `Q ${leftX} ${laneY} ${leftX} ${laneY - targetDirection * r}`,
    `L ${leftX} ${targetY + targetDirection * r}`,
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

  const cards = getNodes.value.map(node => {
    const { x, y } = node.computedPosition ?? node.position
    return {
      x,
      y,
      width: node.dimensions?.width || DEFAULT_NODE_WIDTH,
      height: node.dimensions?.height || DEFAULT_NODE_HEIGHT
    }
  })
  const laneY = findLoopbackLane(
    { x: sourceX + LOOP_OFFSET_X, y: sourceY },
    { x: targetX - LOOP_OFFSET_X, y: targetY },
    cards
  )
  return buildLoopbackPath(sourceX, sourceY, targetX, targetY, laneY)
})
</script>
