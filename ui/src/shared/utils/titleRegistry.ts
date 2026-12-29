import { reactive } from 'vue'

interface Registry {
  [id: string]: string
}

export const titleRegistry = reactive<Registry>({})

export function setTitle(id: string, title: string) {
  if (!id || !title) return
  titleRegistry[id] = title
}
