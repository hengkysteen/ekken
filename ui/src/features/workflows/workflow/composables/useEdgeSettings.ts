import { watch } from 'vue'
import { storeToRefs } from 'pinia'
import type { useWorkflowEditorStore } from '../stores/workflowEditor'

export function useEdgeSettings(editor: ReturnType<typeof useWorkflowEditorStore>) {
  const { edgeStyle, edgeAnimated } = storeToRefs(editor)
  watch([edgeStyle, edgeAnimated], ([type, animated]) => {
    if (editor.flowEdges.length) {
      editor.flowEdges = editor.flowEdges.map(edge => ({ ...edge, type, animated, style: { ...edge.style } }))
    }
  }, { immediate: true })
  return edgeStyle
}
