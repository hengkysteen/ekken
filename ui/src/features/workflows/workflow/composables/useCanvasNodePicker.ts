import { computed, onScopeDispose, shallowRef } from 'vue'
import { useNodeStore } from '@workflows/node/stores/node'
import type { AddNodeParams } from './useWorkflowActions'

type PickerSource = { id: string; handleType: string }
type PickerState =
  | { phase: 'idle' }
  | { phase: 'open'; source?: PickerSource }
  | { phase: 'closing'; source?: PickerSource; node?: AddNodeParams }

export function useCanvasNodePicker(placeNode: (node: AddNodeParams, source?: PickerSource) => void) {
  const nodeStore = useNodeStore()
  const picker = shallowRef<PickerState>({ phase: 'idle' })
  const showNodePicker = computed(() => picker.value.phase === 'open')

  function onAddNodeFromHandle(source: PickerSource) {
    if (picker.value.phase !== 'idle') return
    picker.value = { phase: 'open', source }
  }

  function addFirstTrigger() {
    if (picker.value.phase !== 'idle') return
    nodeStore.catalogFilterGroup = 'Trigger'
    picker.value = { phase: 'open' }
  }

  function onPickNode(node: AddNodeParams) {
    if (picker.value.phase !== 'open') return
    picker.value = { phase: 'closing', source: picker.value.source, node }
  }

  function onPickerVisibilityChange(show: boolean) {
    if (!show && picker.value.phase === 'open') {
      picker.value = { phase: 'closing' }
    }
  }

  function onPickerAfterLeave() {
    const finished = picker.value
    if (finished.phase === 'idle') return
    picker.value = { phase: 'idle' }
    nodeStore.catalogFilterGroup = null

    if (finished.phase === 'closing' && finished.node) {
      placeNode(finished.node, finished.source)
    }
  }

  onScopeDispose(() => {
    if (picker.value.phase !== 'idle') nodeStore.catalogFilterGroup = null
  })

  return { showNodePicker, onAddNodeFromHandle, addFirstTrigger, onPickNode, onPickerVisibilityChange, onPickerAfterLeave }
}
