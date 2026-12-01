import { api } from './client'
import type {
  AdminListenerState,
  AuthProfile,
  AuthStatus,
  BackupDocument,
  BackupImportResult,
  BackupMode,
  Certificate,
  CertificateInput,
  DashboardStats,
  DdnsTask,
  DdnsTaskInput,
  GatewayHost,
  GatewayHostInput,
  LoginPayload,
  Provider,
  ProviderInput,
  SecuritySettingsInput,
  SecuritySettingsState,
  StreamForward,
  StreamForwardInput,
  SystemInfo,
  Tunnel,
  TunnelInput,
  UpdateCheckResult,
  UpdateState,
  WSTicket,
} from './types'

export const authApi = {
  status: () => api.get<AuthStatus>('/auth/status'),
  setup: (username: string, password: string) =>
    api.post<LoginPayload>('/auth/setup', { username, password }),
  login: (username: string, password: string) =>
    api.post<LoginPayload>('/auth/login', { username, password }),
  me: () => api.get<AuthProfile>('/auth/me'),
  rename: (username: string, currentPassword: string) =>
    api.put<LoginPayload>('/auth/username', {
      username,
      current_password: currentPassword,
    }),
  changePassword: (currentPassword: string, newPassword: string) =>
    api.put<{ updated: boolean; token: string; expires_at: string }>('/auth/password', {
      current_password: currentPassword,
      new_password: newPassword,
    }),
  logoutAll: () => api.post<{ updated: boolean }>('/auth/logout-all'),
  wsTicket: () => api.post<WSTicket>('/auth/ws-ticket'),
}

export const securityApi = {
  get: () => api.get<SecuritySettingsState>('/settings/security'),
  update: (input: SecuritySettingsInput) =>
    api.put<SecuritySettingsState>('/settings/security', input),
  updateAdminPort: (port: number) =>
    api.put<AdminListenerState>('/settings/admin-port', { port }),
}

export const dashboardApi = {
  stats: () => api.get<DashboardStats>('/dashboard/stats'),
}

export const updateApi = {
  /** force=true 绕过服务端 60 秒缓存，用于手动点击「检查更新」。 */
  check: (force = false) =>
    api.get<UpdateCheckResult>(`/system/update/check${force ? '?force=1' : ''}`),
  status: () => api.get<UpdateState>('/system/update/status'),
  apply: (tag: string) => api.post<UpdateState>('/system/update/apply', { tag }),
}

export const systemApi = {
  info: () => api.get<SystemInfo>('/system/info'),
}

export const hostApi = {
  list: () => api.get<GatewayHost[]>('/gateway/hosts'),
  create: (input: GatewayHostInput) => api.post<GatewayHost>('/gateway/hosts', input),
  update: (id: number, input: GatewayHostInput) =>
    api.put<GatewayHost>(`/gateway/hosts/${id}`, input),
  remove: (id: number) => api.delete<{ deleted: boolean }>(`/gateway/hosts/${id}`),
  toggle: (id: number) => api.patch<GatewayHost>(`/gateway/hosts/${id}/toggle`),
}

export const streamApi = {
  list: () => api.get<StreamForward[]>('/gateway/streams'),
  create: (input: StreamForwardInput) =>
    api.post<StreamForward>('/gateway/streams', input),
  update: (id: number, input: StreamForwardInput) =>
    api.put<StreamForward>(`/gateway/streams/${id}`, input),
  remove: (id: number) => api.delete<{ deleted: boolean }>(`/gateway/streams/${id}`),
  toggle: (id: number) => api.patch<StreamForward>(`/gateway/streams/${id}/toggle`),
}

export const certApi = {
  list: () => api.get<Certificate[]>('/certs'),
  create: (input: CertificateInput) => api.post<Certificate>('/certs', input),
  renew: (id: number) => api.post<{ id: number; status: string }>(`/certs/${id}/renew`),
  remove: (id: number) => api.delete<{ deleted: boolean }>(`/certs/${id}`),
}

export const ddnsApi = {
  list: () => api.get<DdnsTask[]>('/ddns'),
  create: (input: DdnsTaskInput) => api.post<DdnsTask>('/ddns', input),
  update: (id: number, input: DdnsTaskInput) => api.put<DdnsTask>(`/ddns/${id}`, input),
  remove: (id: number) => api.delete<{ deleted: boolean }>(`/ddns/${id}`),
  sync: (id: number) => api.post<{ id: number; status: string }>(`/ddns/${id}/sync`),
}

export const tunnelApi = {
  list: () => api.get<Tunnel[]>('/tunnels'),
  create: (input: TunnelInput) => api.post<Tunnel>('/tunnels', input),
  update: (id: number, input: TunnelInput) => api.put<Tunnel>(`/tunnels/${id}`, input),
  remove: (id: number) => api.delete<{ deleted: boolean }>(`/tunnels/${id}`),
  toggle: (id: number) => api.patch<Tunnel>(`/tunnels/${id}/toggle`),
}

export const backupApi = {
  download: () => api.download('/settings/backup'),
  restore: (mode: BackupMode, document: BackupDocument) =>
    api.post<BackupImportResult>(`/settings/import?mode=${mode}`, document),
}

export const providerApi = {
  list: () => api.get<Provider[]>('/providers'),
  create: (input: ProviderInput) => api.post<Provider>('/providers', input),
  update: (id: number, input: ProviderInput) => api.put<Provider>(`/providers/${id}`, input),
  remove: (id: number) => api.delete<{ deleted: boolean }>(`/providers/${id}`),
}
