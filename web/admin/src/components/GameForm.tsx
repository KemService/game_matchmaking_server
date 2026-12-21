import { useState, type FormEvent } from 'react'
import type { GameInput, GameStatus, Mode } from '../api/types'
import { ErrorMessage } from './Feedback'

const modeIDPattern = /^[a-z0-9][a-z0-9_-]{1,63}$/
type NumericModeField =
  | 'team_count'
  | 'players_per_team'
  | 'initial_mmr_range'
  | 'expand_step'
  | 'expand_interval_sec'
  | 'max_mmr_range'
  | 'max_wait_sec'
  | 'ready_check_timeout_sec'

interface ModeDraft {
  mode_id: string
  display_name: string
  enabled: boolean
  allow_bot_fill: boolean
  ready_check_enabled: boolean
  team_count: string
  players_per_team: string
  initial_mmr_range: string
  expand_step: string
  expand_interval_sec: string
  max_mmr_range: string
  max_wait_sec: string
  ready_check_timeout_sec: string
}

const numericFields: { key: NumericModeField; label: string; integer: boolean; step: string }[] = [
  { key: 'team_count', label: 'Số đội (team_count)', integer: true, step: '1' },
  { key: 'players_per_team', label: 'Người mỗi đội (players_per_team)', integer: true, step: '1' },
  { key: 'initial_mmr_range', label: 'Khoảng MMR ban đầu', integer: false, step: 'any' },
  { key: 'max_mmr_range', label: 'Khoảng MMR tối đa', integer: false, step: 'any' },
  { key: 'expand_step', label: 'Bước nới MMR', integer: false, step: 'any' },
  { key: 'expand_interval_sec', label: 'Chu kỳ nới (giây)', integer: true, step: '1' },
  { key: 'max_wait_sec', label: 'Thời gian chờ tối đa (giây)', integer: true, step: '1' },
  { key: 'ready_check_timeout_sec', label: 'Timeout ready check (giây)', integer: true, step: '1' },
]

function toDraft(mode: Mode): ModeDraft {
  return {
    mode_id: mode.mode_id,
    display_name: mode.display_name,
    enabled: mode.enabled,
    allow_bot_fill: mode.allow_bot_fill,
    ready_check_enabled: mode.ready_check_enabled,
    team_count: String(mode.team_count),
    players_per_team: String(mode.players_per_team),
    initial_mmr_range: String(mode.initial_mmr_range),
    expand_step: String(mode.expand_step),
    expand_interval_sec: String(mode.expand_interval_sec),
    max_mmr_range: String(mode.max_mmr_range),
    max_wait_sec: String(mode.max_wait_sec),
    ready_check_timeout_sec: String(mode.ready_check_timeout_sec),
  }
}

export function defaultMode(): Mode {
  return {
    mode_id: 'duel',
    display_name: 'Duel 1v1',
    enabled: true,
    team_count: 2,
    players_per_team: 1,
    initial_mmr_range: 100,
    expand_step: 50,
    expand_interval_sec: 10,
    max_mmr_range: 600,
    max_wait_sec: 60,
    allow_bot_fill: false,
    ready_check_enabled: false,
    ready_check_timeout_sec: 15,
  }
}

function parseNumber(raw: string): number | null {
  const text = raw.trim()
  if (text === '') return null
  const value = Number(text)
  return Number.isFinite(value) ? value : null
}

function runeLength(text: string): number {
  return Array.from(text).length
}

export function validateModes(drafts: ModeDraft[]): { errors: string[]; modes: Mode[] } {
  const errors: string[] = []
  const modes: Mode[] = []
  if (drafts.length < 1) errors.push('modes: cần ít nhất 1 mode')
  if (drafts.length > 50) errors.push('modes: tối đa 50 mode')

  const seen = new Map<string, number>()
  drafts.forEach((draft, i) => {
    const field = (name: string) => `modes[${i}].${name}`
    const modeID = draft.mode_id.trim()
    if (!modeIDPattern.test(modeID)) {
      errors.push(`${field('mode_id')}: phải khớp ^[a-z0-9][a-z0-9_-]{1,63}$`)
    } else if (seen.has(modeID)) {
      errors.push(`${field('mode_id')}: mode_id "${modeID}" trùng với modes[${seen.get(modeID)}].mode_id`)
    } else {
      seen.set(modeID, i)
    }

    const displayLength = runeLength(draft.display_name.trim())
    if (displayLength < 1 || displayLength > 100) {
      errors.push(`${field('display_name')}: độ dài phải từ 1 đến 100`)
    }

    const values = {} as Record<NumericModeField, number>
    let numbersOK = true
    for (const def of numericFields) {
      const value = parseNumber(draft[def.key])
      if (value === null) {
        errors.push(`${field(def.key)}: phải là số`)
        numbersOK = false
        continue
      }
      if (def.integer && !Number.isInteger(value)) {
        errors.push(`${field(def.key)}: phải là số nguyên`)
        numbersOK = false
        continue
      }
      values[def.key] = value
    }
    if (!numbersOK) return

    const range = (key: NumericModeField, min: number, max?: number) => {
      const value = values[key]
      if (value < min || (max !== undefined && value > max)) {
        errors.push(
          max === undefined
            ? `${field(key)}: phải >= ${min}`
            : `${field(key)}: phải nằm trong khoảng ${min} đến ${max}`,
        )
      }
    }
    range('team_count', 1, 100)
    range('players_per_team', 1, 100)
    range('initial_mmr_range', 0)
    range('expand_step', 0)
    range('expand_interval_sec', 1)
    range('max_mmr_range', 0)
    range('max_wait_sec', 5, 3600)
    range('ready_check_timeout_sec', 5, 60)

    if (values.max_mmr_range < values.initial_mmr_range) {
      errors.push(`${field('max_mmr_range')}: phải >= initial_mmr_range`)
    }
    if (values.team_count * values.players_per_team > 200) {
      errors.push(`${field('players_per_team')}: team_count * players_per_team không được vượt quá 200`)
    }

    modes.push({
      mode_id: modeID,
      display_name: draft.display_name.trim(),
      enabled: draft.enabled,
      team_count: values.team_count,
      players_per_team: values.players_per_team,
      initial_mmr_range: values.initial_mmr_range,
      expand_step: values.expand_step,
      expand_interval_sec: values.expand_interval_sec,
      max_mmr_range: values.max_mmr_range,
      max_wait_sec: values.max_wait_sec,
      allow_bot_fill: draft.allow_bot_fill,
      ready_check_enabled: draft.ready_check_enabled,
      ready_check_timeout_sec: values.ready_check_timeout_sec,
    })
  })
  return { errors, modes }
}

export interface GameFormValue {
  game_id: string
  game_code: string
  name: string
  description: string
  status: GameStatus
  modes: Mode[]
}

export function GameForm({
  initial,
  creating,
  busy,
  apiError,
  submitLabel,
  onSubmit,
  onCancel,
  readOnly = false,
}: {
  initial: GameFormValue
  creating: boolean
  busy: boolean
  apiError: string
  submitLabel: string
  onSubmit: (value: GameInput) => void
  onCancel?: () => void
  readOnly?: boolean
}) {
  const [gameCode, setGameCode] = useState(initial.game_code)
  const [name, setName] = useState(initial.name)
  const [description, setDescription] = useState(initial.description)
  const [status, setStatus] = useState<GameStatus>(initial.status)
  const [modes, setModes] = useState<ModeDraft[]>(initial.modes.map(toDraft))
  const [clientErrors, setClientErrors] = useState<string[]>([])

  function updateMode(index: number, patch: Partial<ModeDraft>) {
    setModes((current) => current.map((mode, i) => (i === index ? { ...mode, ...patch } : mode)))
  }

  function addMode() {
    const next = defaultMode()
    next.mode_id = ''
    next.display_name = ''
    setModes((current) => [...current, toDraft(next)])
  }

  function removeMode(index: number) {
    setModes((current) => current.filter((_, i) => i !== index))
  }

  function submit(event: FormEvent) {
    event.preventDefault()
    const errors: string[] = []
    const gameCodeLength = runeLength(gameCode.trim())
    if (gameCodeLength < 1 || gameCodeLength > 255) errors.push('game_code: độ dài phải từ 1 đến 255')
    const nameLength = runeLength(name.trim())
    if (nameLength < 1 || nameLength > 100) errors.push('name: độ dài phải từ 1 đến 100')
    const checked = validateModes(modes)
    errors.push(...checked.errors)
    setClientErrors(errors)
    if (errors.length > 0) return

    const body: GameInput = {
      game_code: gameCode.trim(),
      name: name.trim(),
      description,
      status,
      modes: checked.modes,
    }
    onSubmit(body)
  }

  return (
    <form className="form" onSubmit={submit} noValidate>
      <fieldset className="form-fields" disabled={readOnly}>
      <div className="grid-2">
        {!creating && (
          <label>
            Game ID
            <input value={initial.game_id} readOnly disabled />
          </label>
        )}
        <label>
          Tên game
          <input value={name} onChange={(e) => setName(e.target.value)} />
        </label>
        <label>
          Game code
          <input value={gameCode} onChange={(e) => setGameCode(e.target.value)} maxLength={255} />
        </label>
        <label>
          Trạng thái
          <select value={status} onChange={(e) => setStatus(e.target.value as GameStatus)}>
            <option value="enabled">Đang bật</option>
            <option value="disabled">Đã tắt</option>
          </select>
        </label>
        <label>
          Mô tả
          <input value={description} onChange={(e) => setDescription(e.target.value)} />
        </label>
      </div>

      <div className="section-header">
        <h3>Danh sách mode ({modes.length})</h3>
        <button type="button" className="btn btn-small" onClick={addMode} disabled={modes.length >= 50}>
          + Thêm mode
        </button>
      </div>

      {modes.map((mode, index) => (
        <fieldset className="mode-card" key={index}>
          <legend>Mode #{index + 1}</legend>
          <div className="grid-3">
            <label>
              mode_id
              <input value={mode.mode_id} onChange={(e) => updateMode(index, { mode_id: e.target.value })} />
            </label>
            <label>
              Tên hiển thị
              <input value={mode.display_name} onChange={(e) => updateMode(index, { display_name: e.target.value })} />
            </label>
            <div className="checkbox-group">
              <label className="checkbox">
                <input type="checkbox" checked={mode.enabled} onChange={(e) => updateMode(index, { enabled: e.target.checked })} />
                Bật mode
              </label>
              <label className="checkbox">
                <input
                  type="checkbox"
                  checked={mode.allow_bot_fill}
                  onChange={(e) => updateMode(index, { allow_bot_fill: e.target.checked })}
                />
                Cho phép bot lấp chỗ
              </label>
              <label className="checkbox">
                <input
                  type="checkbox"
                  checked={mode.ready_check_enabled}
                  onChange={(e) => updateMode(index, { ready_check_enabled: e.target.checked })}
                />
                Ready check
              </label>
            </div>
            {numericFields.map((def) => (
              <label key={def.key}>
                {def.label}
                <input
                  type="number"
                  step={def.step}
                  value={mode[def.key]}
                  onChange={(e) => updateMode(index, { [def.key]: e.target.value })}
                />
              </label>
            ))}
          </div>
          <div className="actions actions-end">
            <button type="button" className="btn btn-small btn-danger-outline" onClick={() => removeMode(index)}>
              Xóa mode
            </button>
          </div>
        </fieldset>
      ))}

      {clientErrors.length > 0 && (
        <div className="alert alert-error" role="alert">
          <ul className="error-list">
            {clientErrors.map((err) => (
              <li key={err}>{err}</li>
            ))}
          </ul>
        </div>
      )}
      <ErrorMessage message={apiError} />

      {!readOnly && (
        <div className="actions">
          <button type="submit" className="btn btn-primary" disabled={busy}>
            {busy ? 'Đang lưu…' : submitLabel}
          </button>
          {onCancel && (
            <button type="button" className="btn" onClick={onCancel} disabled={busy}>
              Hủy
            </button>
          )}
        </div>
      )}
      </fieldset>
    </form>
  )
}
