import { request, del, postJson, putJson } from '@shared/api/request'

export interface CredentialMeta {
  provider?: string
  session_id?: string
  [key: string]: unknown
}

export interface Credential {
  id: string
  name: string
  key: string
  value?: string   // Only present when fetched by ID
  type?: string    // "generic" or "connector"
  meta?: CredentialMeta // Additional connector metadata
  tags: string[]
  created_at?: string
  updated_at?: string
}

export type ConnectionType = 'qr_code' | 'oauth'

export interface ConnectorSchema {
  provider: string
  name: string
  description: string
  connection_type: ConnectionType
  qr_url?: string
  status_poll_url?: string
  start_url?: string
  password_url?: string
  confirm_url?: string
  scan_hint?: string
  icon?: string
}

export interface CreateCredentialPayload {
  name: string
  key: string
  value: string
  type?: string
  meta?: CredentialMeta
  tags: string[]
}

export interface UpdateCredentialPayload {
  name: string
  key: string
  value: string
  type?: string
  meta?: CredentialMeta
  tags: string[]
}

export const credentialsApi = {
  list: () => request<Credential[]>('/credentials'),
  connectors: () => request<ConnectorSchema[]>('/credentials/connectors'),
  onConnectorCancel: (payload: { provider: string; session_id: string }) =>
    postJson<{ cancelled: boolean }>('/credentials/connectors/on_cancel', payload),
  get: (id: string) => request<Credential>(`/credentials/${id}`),
  create: (payload: CreateCredentialPayload) =>
    postJson<Credential>('/credentials', payload),
  update: (id: string, payload: UpdateCredentialPayload) =>
    putJson<Credential>(`/credentials/${id}`, payload),
  delete: (id: string) =>
    del<{ deleted: string }>(`/credentials/${id}`),
}
