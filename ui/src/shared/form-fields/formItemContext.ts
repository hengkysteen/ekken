import type { InjectionKey } from 'vue'

interface FormItemContext {
  nativeFilePicker?: boolean
  nativeDirectoryPicker?: boolean
  credentialPicker?: boolean
  onFilePick: () => Promise<void>
  onDirectoryPick: () => Promise<void>
  onCredentialPick: () => void
}

export const formItemKey: InjectionKey<FormItemContext> = Symbol('ekFormItem')
