export interface AdminUser {
  id: string
  username: string
  role: 'super_admin' | 'operator' | string
  is_active: boolean
  created_at: string
  last_login_at: string | null
}

export interface Mode {
  mode_id: string
  display_name: string
  enabled: boolean
  team_count: number
  players_per_team: number
  initial_mmr_range: number
  expand_step: number
  expand_interval_sec: number
  max_mmr_range: number
  max_wait_sec: number
  allow_bot_fill: boolean
  ready_check_enabled: boolean
  ready_check_timeout_sec: number
}

export type GameStatus = 'enabled' | 'disabled'

export interface Game {
  game_id: string
  name: string
  description: string
  status: GameStatus
  modes: Mode[]
  created_at: string
  updated_at: string
}

export interface GameInput {
  game_id?: string
  name: string
  description: string
  status: GameStatus
  modes: Mode[]
}

export interface RegistrationKey {
  id: string
  game_id: string
  name: string
  region: string | null
  key_prefix: string
  key_last4: string
  auto_approve: boolean
  created_by: string
  created_at: string
  last_used_at: string | null
  revoked_at: string | null
}

export interface RegistrationKeyCreated extends RegistrationKey {
  key: string
}

export interface HealthResult {
  ok: boolean
  checked_at: string
  latency_ms: number
  http_status: number
  status: string
  current_rooms: number
  max_rooms: number
  cpu_percent: number | null
  error: string | null
}

export type ServerStatus = 'enabled' | 'draining' | 'disabled' | 'pending' | 'offline'
export type ServerSource = 'manual' | 'auto'

export interface GameServer {
  server_id: string
  game_id: string
  region: string
  source: ServerSource
  client_host: string
  client_port: number
  control_url: string
  max_rooms: number
  status: ServerStatus
  metadata: Record<string, unknown>
  registration_key_id: string | null
  in_cooldown: boolean
  cooldown_until: string | null
  consecutive_failures: number
  last_health: HealthResult | null
  last_registered_at: string | null
  created_at: string
  updated_at: string
}

export interface ServerCreateInput {
  server_id: string
  game_id: string
  region?: string
  client_host: string
  client_port: number
  control_url: string
  max_rooms: number
  status: 'enabled' | 'disabled'
  metadata: Record<string, unknown>
}

export interface ServerPatchInput {
  region?: string
  client_host?: string
  client_port?: number
  control_url?: string
  max_rooms?: number
  status?: 'enabled' | 'draining' | 'disabled'
  metadata?: Record<string, unknown>
}

export interface PingResponse {
  server: GameServer
  health: HealthResult
}

export interface Overview {
  generated_at: string
  queued_players_total: number
  queues: {
    game_id: string
    mode: string
    region: string
    queued_players: number
    oldest_wait_sec: number
  }[]
  servers: {
    total: number
    by_status: Record<string, number>
    in_cooldown: number
  }
  cooldown_servers: {
    server_id: string
    game_id: string
    cooldown_until: string
  }[]
  matches_created_total: number
  games: {
    total: number
    enabled: number
    disabled: number
  }
}

export interface AuditLog {
  id: number
  actor_type: string
  admin_id: string | null
  actor_name: string
  action: string
  target_type: string
  target_id: string
  diff: unknown
  ip_address: string | null
  created_at: string
}

export interface Page<T> {
  items: T[]
  page: number
  page_size: number
  total: number
}

export interface ErrorEnvelope {
  error: {
    code: string
    message: string
    details?: Record<string, unknown>
  }
}
