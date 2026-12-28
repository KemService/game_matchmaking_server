export interface AdminUser {
  id: string
  username: string
  display_name: string
  email: string
  role: 'super_admin' | 'operator' | string
  is_active: boolean
  status: 'pending' | 'active' | 'disabled' | string
  can_read: boolean
  can_write: boolean
  created_at: string
  last_login_at: string | null
}

export interface Mode {
  mode_id: string
  display_name: string
  enabled: boolean
  algorithm: string
  algorithm_config: Record<string, AlgorithmValue>
  ready_check_enabled: boolean
  ready_check_timeout_sec: number
}

export type TeamMatchMode = Omit<Mode, "ready_check_enabled"> & { solo_mode_id: string }

export type GameStatus = 'enabled' | 'disabled'

export interface Game {
  game_id: string
  game_code: string
  name: string
  description: string
  status: GameStatus
  modes: Mode[]
  custom_match_modes?: Mode[]
  team_match_modes?: TeamMatchMode[]
  created_at: string
  updated_at: string
}

export interface GameInput {
  game_code: string
  name: string
  description: string
  status: GameStatus
  modes: Mode[]
  custom_match_modes?: Mode[]
  team_match_modes?: TeamMatchMode[]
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
  metrics?: { max_matches?: number; max_players?: number; max_bots?: number; active_matches: number; player_count: number; bot_count: number; status: 'READY' | 'FULL' | 'DRAINING' }
  ok: boolean
  checked_at: string
  latency_ms: number
  http_status: number | null
  error: string | null
}

export interface GameServer {
  verification_pending?: boolean
  admission_paused: boolean
  server_id: string
  game_id: string
  region: string
  game_name: string
  is_approved: boolean
  health_url: string
  config_url: string
  start_url?: string
  stop_url?: string
  reset_url?: string
  drain_url: string
  resume_url: string
  accept_url: string
  is_online: boolean
  unresponsive: boolean
  unresponsive_since?: string | null
  metadata: Record<string, unknown>
  registration_key_id: string | null
  in_cooldown: boolean
  cooldown_until: string | null
  last_health: HealthResult | null
  last_registered_at: string | null
  created_at: string
  updated_at: string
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
    in_unresponsive: number
  }
  cooldown_servers: {
    server_id: string
    game_id: string
    cooldown_until: string
  }[]
  unresponsive_servers: {
    server_id: string
    game_id: string
    unresponsive_since: string | null
    is_online: boolean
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

export type AlgorithmValue = string | number | boolean

export interface AlgorithmField {
  key: string
  label: string
  group: string
  type: 'number' | 'integer' | 'boolean' | 'select'
  default: AlgorithmValue
  min?: number
  max?: number
  options?: string[]
  enabled_by?: string
  zero_or_greater_than?: string
}

export interface AlgorithmSchema {
  id: string
  name: string
  fields: AlgorithmField[]
}

export type UserServiceConfig = {
  auth_enabled: boolean
  secret_configured: boolean
  timeout_ms: number
  max_response_kb: number
  endpoints: { name: string; env: string; method: string; url: string }[]
}

export type UserServiceHealth = {
  healthy: boolean
  status_code: number
  error_code: string
  error: string
  latency_ms: number
  checked_at: string
}
