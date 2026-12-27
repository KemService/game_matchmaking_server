import type {
  AdminUser,
  AuditLog,
  Game,
  GameInput,
  GameServer,
  Overview,
  Page,
  PingResponse,
  RegistrationKey,
  RegistrationKeyCreated,
  UserServiceConfig,
  UserServiceHealth,
} from './types'

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly details?: Record<string, unknown>
  readonly retryAfterSeconds?: number

  constructor(status: number, code: string, message: string, details?: Record<string, unknown>, retryAfterSeconds?: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.details = details
    this.retryAfterSeconds = retryAfterSeconds
  }
}

export function errorMessage(err: unknown): string {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error && err.message) return err.message
  return 'An unknown error occurred'
}

type Query = Record<string, string | number | undefined | null>

export function buildQuery(params: Query): string {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null || value === '') continue
    search.set(key, String(value))
  }
  const text = search.toString()
  return text ? `?${text}` : ''
}

const LOGIN_PATH = '/api/admin/auth/login'
const CHANGE_PASSWORD_PATH = '/api/admin/auth/change-password'

function redirectToLogin() {
  if (window.location.pathname !== '/login') {
    const next = window.location.pathname + window.location.search
    window.location.replace(`/login?next=${encodeURIComponent(next)}`)
  }
}

interface RequestOptions {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'
  body?: unknown
  signal?: AbortSignal
}

interface Envelope<T> {
  success: boolean
  error_code: string
  error_message: string
  data: T
  details?: Record<string, unknown>
}

async function readError(res: Response): Promise<ApiError> {
  let code = 'HTTP_ERROR'
  let message = `Request failed (HTTP ${res.status})`
  let details: Record<string, unknown> | undefined
  try {
    const data = (await res.json()) as Partial<Envelope<null>> | null
    code = data?.error_code || code
    message = data?.error_message || message
    details = data?.details
  } catch {
    // The body is not a JSON envelope; keep the default message.
  }
  const retryAfter = Number(res.headers.get('Retry-After'))
  return new ApiError(res.status, code, message, details, retryAfter > 0 ? retryAfter : undefined)
}

export async function request<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = {
    'X-Requested-With': 'XMLHttpRequest',
  }
  if (options.body !== undefined) headers['Content-Type'] = 'application/json'

  let res: Response
  try {
    res = await fetch(path, {
      method: options.method ?? 'GET',
      credentials: 'same-origin',
      headers,
      body: options.body !== undefined ? JSON.stringify(options.body) : undefined,
      signal: options.signal,
    })
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err
    throw new ApiError(0, 'NETWORK_ERROR', 'Could not connect to the server')
  }

  if (!res.ok) {
    const error = await readError(res)
    if (res.status === 401) {
      const isLogin = path === LOGIN_PATH
      // Đổi mật khẩu trả 401 INVALID_CREDENTIALS khi mật khẩu hiện tại sai; session vẫn còn hiệu lực.
      const wrongCurrentPassword = path === CHANGE_PASSWORD_PATH && error.code === 'INVALID_CREDENTIALS'
      if (!isLogin && !wrongCurrentPassword) redirectToLogin()
    }
    throw error
  }

  if (res.status === 204) return undefined as T
  const text = await res.text()
  if (!text) return undefined as T
  return (JSON.parse(text) as Envelope<T>).data
}

const base = '/api/admin'
const enc = encodeURIComponent

export const api = {
  login: (username: string, password: string) =>
    request<AdminUser>(LOGIN_PATH, { method: 'POST', body: { username, password } }),
  register: (body: { username: string; password: string; display_name: string; email: string }) =>
    request<AdminUser>(`${base}/auth/register`, { method: 'POST', body }),
  updateProfile: (body: { display_name: string; email: string }) =>
    request<AdminUser>(`${base}/auth/profile`, { method: 'PATCH', body }),
  logout: () => request<void>(`${base}/auth/logout`, { method: 'POST' }),
  me: () => request<AdminUser>(`${base}/auth/me`),
  changePassword: (current_password: string, new_password: string) =>
    request<void>(CHANGE_PASSWORD_PATH, { method: 'POST', body: { current_password, new_password } }),

  overview: (signal?: AbortSignal) => request<Overview>(`${base}/overview`, { signal }),
  userService: (signal?: AbortSignal) => request<UserServiceConfig>(`${base}/user-service`, { signal }),
  checkUserService: () => request<UserServiceHealth>(`${base}/user-service/check`, { method: 'POST' }),
  gameServerAPIAddress: (signal?: AbortSignal) =>
    request<{ base_url: string }>(`${base}/servers/api-address`, { signal }),

  listGames: (params: { status?: string; q?: string; page?: number; page_size?: number }) =>
    request<Page<Game>>(`${base}/games${buildQuery(params)}`),
  getGame: (gameId: string) => request<Game>(`${base}/games/${enc(gameId)}`),
  createGame: (body: GameInput) => request<Game>(`${base}/games`, { method: 'POST', body }),
  updateGame: (gameId: string, body: GameInput) =>
    request<Game>(`${base}/games/${enc(gameId)}`, { method: 'PUT', body }),
  deleteGame: (gameId: string) => request<void>(`${base}/games/${enc(gameId)}`, { method: 'DELETE' }),

  listKeys: (gameId: string) =>
    request<{ items: RegistrationKey[] }>(`${base}/games/${enc(gameId)}/registration-keys`),
  createKey: (gameId: string, body: { name: string; region: string | null; auto_approve: boolean }) =>
    request<RegistrationKeyCreated>(`${base}/games/${enc(gameId)}/registration-keys`, { method: 'POST', body }),
  revokeKey: (keyId: string) =>
    request<void>(`${base}/registration-keys/${enc(keyId)}`, { method: 'DELETE' }),

  listServers: (params: {
    game_id?: string
    region?: string
    status?: string
    unresponsive?: string
    page?: number
    page_size?: number
  }) => request<Page<GameServer>>(`${base}/servers${buildQuery(params)}`),
  lifecycle: (id: string, action: 'start' | 'stop' | 'reset', confirmed?: string) =>
    request<void>(`${base}/servers/${enc(id)}/${action}${buildQuery({ confirmed })}`, { method: 'POST' }),
  changeAdmission: (id: string, action: 'drain' | 'resume') =>
    request<GameServer>(`${base}/servers/${enc(id)}/${action}`, { method: 'POST' }),
  getServerConfig: (id: string, signal: AbortSignal) =>
    request<Record<string, unknown>>(`${base}/servers/${enc(id)}/config`, { signal }),
  patchServerConfig: (id: string, body: Record<string, unknown>) =>
    request<{ config: Record<string, unknown> }>(`${base}/servers/${enc(id)}/config`, { method: 'PATCH', body }),
  approveServer: (serverId: string, is_approved: boolean) =>
    request<GameServer>(`${base}/servers/${enc(serverId)}/approve`, { method: 'POST', body: { is_approved } }),
  pingServer: (serverId: string) =>
    request<PingResponse>(`${base}/servers/${enc(serverId)}/ping`, { method: 'POST' }),
  deleteServer: (serverId: string) =>
    request<void>(`${base}/servers/${enc(serverId)}`, { method: 'DELETE' }),

  listAdminUsers: (params: { status?: string; page?: number; page_size?: number }) =>
    request<Page<AdminUser>>(`${base}/users${buildQuery(params)}`),
  approveAdminUser: (id: string) =>
    request<AdminUser>(`${base}/users/${enc(id)}/approve`, { method: 'POST' }),
  rejectAdminUser: (id: string) => request<void>(`${base}/users/${enc(id)}/reject`, { method: 'POST' }),
  updateAdminPermissions: (id: string, can_read: boolean, can_write: boolean) =>
    request<AdminUser>(`${base}/users/${enc(id)}/permissions`, { method: 'PATCH', body: { can_read, can_write } }),
  disableAdminUser: (id: string) =>
    request<AdminUser>(`${base}/users/${enc(id)}/disable`, { method: 'POST' }),
  enableAdminUser: (id: string) =>
    request<AdminUser>(`${base}/users/${enc(id)}/enable`, { method: 'POST' }),

  auditLogs: (params: {
    actor_type?: string
    action?: string
    target_type?: string
    target_id?: string
    from?: string
    to?: string
    page?: number
    page_size?: number
  }) => request<Page<AuditLog>>(`${base}/audit-logs${buildQuery(params)}`),
}
