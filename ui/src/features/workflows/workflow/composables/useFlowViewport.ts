import { computed, watch, type Ref } from 'vue'
import { useMouseInElement } from '@vueuse/core'
import type { useVueFlow } from '@vue-flow/core'
import type { useWorkflowEditorStore } from '../stores/workflowEditor'

export function useFlowViewport(
  { viewport, dimensions, setViewport, onMoveEnd }: ReturnType<typeof useVueFlow>,
  editor: ReturnType<typeof useWorkflowEditorStore>,
  container: Ref<HTMLElement | null>,
) {
  const { elementX, elementY } = useMouseInElement(container)
  const viewportCenter = computed(() => ({
    x: (-viewport.value.x + dimensions.value.width / 2) / viewport.value.zoom,
    y: (-viewport.value.y + dimensions.value.height / 2) / viewport.value.zoom,
  }))

  watch(() => editor.savedViewport, (saved) => {
    if (saved && typeof saved.x === 'number') setViewport(saved)
  }, { deep: true })

  onMoveEnd(({ flowTransform: { x, y, zoom } }) => {
    editor.savedViewport = { x, y, zoom }
  })

  function getDropPosition() {
    const { x, y, zoom } = viewport.value
    return { x: (elementX.value - x) / zoom, y: (elementY.value - y) / zoom }
  }

  return { viewportCenter, getDropPosition }
}
