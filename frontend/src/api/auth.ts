import { apiFetch } from './client'

export const login = (password: string) =>
  apiFetch<{ token: string }>('/login', {
    method: 'POST',
    body: JSON.stringify({ password }),
  })

export const changePassword = (currentPassword: string, newPassword: string) =>
  apiFetch<void>('/password', {
    method: 'PUT',
    body: JSON.stringify({ currentPassword, newPassword }),
  })
