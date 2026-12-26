import { createPinia, setActivePinia } from 'pinia'
import { effectScope } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useNodeStore } from '@workflows/node/stores/node'
import { useCanvasNodePicker } from './useCanvasNodePicker'

let scope: ReturnType<typeof effectScope>

beforeEach(() => {
  setActivePinia(createPinia())
  scope = effectScope()
})

afterEach(() => scope.stop())

describe('canvas node picker', () => {
  it('places only the first choice after the dialog closes and keeps its source handle', () => {
    const placeNode = vi.fn()
    const picker = scope.run(() => useCanvasNodePicker(placeNode))!
    const source = { id: 'start', handleType: 'success' }
    const node = { type: 'task' }

    picker.onAddNodeFromHandle(source)
    expect(picker.showNodePicker.value).toBe(true)
    picker.onPickNode(node)
    picker.onPickNode({ type: 'other' })
    picker.onPickerVisibilityChange(false)
    picker.addFirstTrigger()

    expect(picker.showNodePicker.value).toBe(false)
    expect(placeNode).not.toHaveBeenCalled()
    picker.onPickerAfterLeave()
    picker.onPickerAfterLeave()

    expect(placeNode).toHaveBeenCalledExactlyOnceWith(node, source)
  })

  it('clears the trigger filter on dismissal and allows reopening', () => {
    const placeNode = vi.fn()
    const picker = scope.run(() => useCanvasNodePicker(placeNode))!
    const catalog = useNodeStore()

    picker.addFirstTrigger()
    expect(catalog.catalogFilterGroup).toBe('Trigger')
    picker.onPickerVisibilityChange(false)
    picker.onPickerAfterLeave()

    expect(catalog.catalogFilterGroup).toBeNull()
    expect(placeNode).not.toHaveBeenCalled()
    picker.addFirstTrigger()
    expect(picker.showNodePicker.value).toBe(true)
  })
})
