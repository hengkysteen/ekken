import { request } from '@shared/api/request'

export interface Credential {
  id: string
  name: string
  key: string
  value?: string   // Only present when fetched by ID
  type?: string    // "generic" or "connector"
  meta?: Record<string, any> // Additional connector metadata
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
  icon?: string
}

export interface CreateCredentialPayload {
  name: string
  key: string
  value: string
  type?: string
  meta?: Record<string, any>
  tags: string[]
}

export interface UpdateCredentialPayload {
  name: string
  key: string
  value: string
  type?: string
  meta?: Record<string, any>
  tags: string[]
}

export const credentialsApi = {
  list: () => request<Credential[]>('/credentials'),
  connectors: () => request<ConnectorSchema[]>('/credentials/connectors'),
  onConnectorCancel: (payload: { provider: string; session_id: string }) =>
    request<{ cancelled: boolean }>('/credentials/connectors/on_cancel', { method: 'POST', body: JSON.stringify(payload) }),
  get: (id: string) => request<Credential>(`/credentials/${id}`),
  create: (payload: CreateCredentialPayload) =>
    request<Credential>('/credentials', { method: 'POST', body: JSON.stringify(payload) }),
  update: (id: string, payload: UpdateCredentialPayload) =>
    request<Credential>(`/credentials/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  delete: (id: string) =>
    request<{ deleted: string }>(`/credentials/${id}`, { method: 'DELETE' }),
}
