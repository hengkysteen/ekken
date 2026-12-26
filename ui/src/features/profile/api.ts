import { request, postJson, putJson } from '@shared/api/request'

export interface Profile {
  name: string
  pin_enabled: boolean
  updated_at?: string
  pin_updated_at?: string
  security_question?: string
}

export interface UpdateProfilePayload {
  name: string
  pin_enabled: boolean
  pin?: string
  security_question?: string
  security_answer?: string
}

export interface ResetPinPayload {
  answer: string
  new_pin: string
}

export const profileApi = {
  get: () => request<Profile>('/profile'),
  update: (payload: UpdateProfilePayload) =>
    putJson<Profile>('/profile', payload),
  verifyPin: (pin: string) =>
    postJson<{ valid: boolean }>('/profile/pin/verify', { pin }),
  resetPin: (payload: ResetPinPayload) =>
    postJson<boolean>('/profile/pin/reset', payload),
}
