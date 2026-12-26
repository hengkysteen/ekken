import { request, del, postJson, putJson } from '@shared/api/request'
import type { MyNodesItem } from '@workflows/mynode/types'

export const mynodeApi = {
  getMyNodesItems: () => request<MyNodesItem[]>('/mynodes'),
  saveMyNodesItem: (item: Partial<MyNodesItem>) =>
    postJson<MyNodesItem>('/mynodes', item),
  deleteMyNodesItem: (id: string) =>
    del<void>(`/mynodes/${id}`),
  updateMyNodesItem: (id: string, item: Partial<MyNodesItem>) =>
    putJson<MyNodesItem>(`/mynodes/${id}`, item),
}
