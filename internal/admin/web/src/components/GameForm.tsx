import { useEffect, useState, type FormEvent } from 'react'
import { request, errorMessage } from '../api/client'
import type { AlgorithmField, AlgorithmSchema, AlgorithmValue, GameInput, GameStatus, Mode } from '../api/types'
import { ErrorMessage, StatusBadge } from './Feedback'
import { Notice } from './ui'

const modeIDPattern = /^[a-z0-9][a-z0-9_-]{1,63}$/
interface ModeDraft extends Omit<Mode, 'ready_check_timeout_sec'> {
  ready_check_timeout_sec: string
  solo_mode_id?: string
  /** Client-only key so cards keep their open state when modes are removed. */
  uid: number
}

let nextUID = 0

function toDraft(mode: Mode): ModeDraft {
  return { ...mode, ready_check_timeout_sec: String(mode.ready_check_timeout_sec), uid: ++nextUID }
}

function defaultMode(): Mode {
  return {
    mode_id: 'duel',
    display_name: 'Duel 1v1',
    enabled: true,
    algorithm: '',
    algorithm_config: {},
    ready_check_enabled: false,
    ready_check_timeout_sec: 15,
  }
}

function runeLength(text: string): number {
  return Array.from(text).length
}

function selectSchema(mode: ModeDraft, schemas: AlgorithmSchema[]) {
  return schemas.find((schema) => schema.id === mode.algorithm) ??
    (mode.algorithm === '' ? schemas[0] : undefined)
}

function fieldValue(mode: ModeDraft, def: AlgorithmField): AlgorithmValue {
  return mode.algorithm_config?.[def.key] ?? def.default
}

function fieldVisible(mode: ModeDraft, def: AlgorithmField, schema: AlgorithmSchema): boolean {
  if (!def.enabled_by) return true
  const dependency = schema.fields.find((field) => field.key === def.enabled_by)
  return dependency !== undefined && fieldValue(mode, dependency) === true
}

function validateModes(drafts: ModeDraft[], schemas: AlgorithmSchema[], fieldPrefix: string): { errors: string[]; modes: Mode[] } {
  const errors: string[] = []
  const modes: Mode[] = []
  if (drafts.length > 50) errors.push('At most 50 modes.')
  const seen = new Set<string>()

  drafts.forEach((draft, i) => {
    const field = (name: string) => `${fieldPrefix}[${i}].${name}`
    const modeID = draft.mode_id.trim()
    const displayName = draft.display_name.trim()
    const timeout = Number(draft.ready_check_timeout_sec)
    if (!modeIDPattern.test(modeID)) errors.push(`${field('mode_id')}: invalid format`)
    if (seen.has(modeID)) errors.push(`${field('mode_id')}: duplicates another mode`)
    seen.add(modeID)
    if (runeLength(displayName) < 1 || runeLength(displayName) > 100) {
      errors.push(`${field('display_name')}: must be 1 to 100 characters`)
    }
    if (!Number.isInteger(timeout) || timeout < 5 || timeout > 60) {
      errors.push(`${field('ready_check_timeout_sec')}: must be a whole number from 5 to 60`)
    }

    const schema = selectSchema(draft, schemas)
    if (!schema) {
      errors.push(`${field('algorithm')}: choose a supported algorithm`)
      return
    }
    const config: Record<string, AlgorithmValue> = {}
    for (const def of schema.fields) {
      if (!fieldVisible(draft, def, schema)) continue
      const raw = fieldValue(draft, def)
      if (def.type === 'number' || def.type === 'integer') {
        const value = typeof raw === 'boolean' || raw === '' ? NaN : Number(raw)
        if (!Number.isFinite(value) || (def.type === 'integer' && !Number.isInteger(value)) ||
          (def.min !== undefined && value < def.min) || (def.max !== undefined && value > def.max)) {
          errors.push(`${field('algorithm_config.' + def.key)}: invalid value`)
          continue
        }
        config[def.key] = value
      } else {
        config[def.key] = raw
      }
    }
    for (const def of schema.fields) {
      if (!def.zero_or_greater_than) continue
      const value = config[def.key]
      const threshold = config[def.zero_or_greater_than]
      if (typeof value === 'number' && typeof threshold === 'number' && value !== 0 && value <= threshold) {
        errors.push(`${field('algorithm_config.' + def.key)}: must be 0 or greater than ${def.zero_or_greater_than}`)
      }
    }
    const { uid: _uid, ...rest } = draft
    modes.push({
      ...rest, mode_id: modeID, display_name: displayName, ready_check_timeout_sec: timeout,
      algorithm: schema.id, algorithm_config: config,
    })
  })
  return { errors, modes }
}

function AlgorithmInput({ def, value, onChange }: {
  def: AlgorithmField
  value: AlgorithmValue
  onChange: (value: AlgorithmValue) => void
}) {
  if (def.type === 'boolean') {
    return <label className="checkbox"><input type="checkbox" checked={value === true}
      onChange={(event) => onChange(event.target.checked)} />{def.label}</label>
  }
  if (def.type === 'select') {
    return <label>{def.label}<select value={String(value)} onChange={(event) => onChange(event.target.value)}>
      {def.options?.map((option) => <option key={option}>{option}</option>)}
    </select></label>
  }
  return <label>{def.label}<input type="number" value={String(value)} min={def.min} max={def.max}
    step={def.type === 'integer' ? 1 : 'any'} onChange={(event) => onChange(event.target.value)} /></label>
}

export interface GameFormValue {
  game_id: string
  game_code: string
  name: string
  description: string
  status: GameStatus
  modes: Mode[]
  custom_match_modes?: Mode[]
  team_match_modes?: NonNullable<GameInput["team_match_modes"]>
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
  const [modeTab, setModeTab] = useState<'solo' | 'custom' | 'team'>('solo')
  const [soloMatchModes, setSoloMatchModes] = useState<ModeDraft[]>(initial.modes.map(toDraft))
  const [customMatchModes, setCustomMatchModes] = useState<ModeDraft[]>((initial.custom_match_modes ?? []).map(toDraft))
  const [teamMatchModes, setTeamMatchModes] = useState<ModeDraft[]>((initial.team_match_modes ?? []).map((mode) => ({
    ...toDraft({ ...mode, ready_check_enabled: false, ready_check_timeout_sec: mode.ready_check_timeout_sec ?? 30 }),
    solo_mode_id: mode.solo_mode_id,
  })))
  const [teamMatchSchemas, setTeamMatchSchemas] = useState<AlgorithmSchema[]>([])
  const editingTeamMatches = modeTab === 'team'
  const [soloMatchSchemas, setSoloMatchSchemas] = useState<AlgorithmSchema[]>([])
  const [customMatchSchemas, setCustomMatchSchemas] = useState<AlgorithmSchema[]>([])
  const editingCustomMatches = modeTab === 'custom'
  const modes = editingTeamMatches ? teamMatchModes : editingCustomMatches ? customMatchModes : soloMatchModes
  const setModes = editingTeamMatches ? setTeamMatchModes : editingCustomMatches ? setCustomMatchModes : setSoloMatchModes
  const schemas = editingTeamMatches ? teamMatchSchemas : editingCustomMatches ? customMatchSchemas : soloMatchSchemas
  const [clientErrors, setClientErrors] = useState<string[]>([])

  const [schemaError, setSchemaError] = useState('')
  const [schemaAttempt, setSchemaAttempt] = useState(0)

  useEffect(() => {
    const abort = new AbortController()
    Promise.all([
      request<AlgorithmSchema[]>('/api/admin/solo-match-algorithms', { signal: abort.signal }),
      request<AlgorithmSchema[]>('/api/admin/custom-match-algorithms', { signal: abort.signal }),
      request<AlgorithmSchema[]>('/api/admin/team-match-algorithms', { signal: abort.signal }),
    ]).then(([result, customMatchResult, teamMatchResult]) => {
        if (!abort.signal.aborted) {
          setSoloMatchSchemas(result)
          setCustomMatchSchemas(customMatchResult)
          setTeamMatchSchemas(teamMatchResult)
          if (result.length === 0) setSchemaError('No matchmaking algorithms are available.')
        }
      })
      .catch((error: unknown) => {
        if (!abort.signal.aborted) setSchemaError(errorMessage(error))
      })
    return () => abort.abort()
  }, [schemaAttempt])

  const [openModes, setOpenModes] = useState(new Set<number>())

  function setModeOpen(uid: number, open: boolean) {
    setOpenModes((current) => {
      if (current.has(uid) === open) return current
      const next = new Set(current)
      if (open) next.add(uid)
      else next.delete(uid)
      return next
    })
  }

  // Show the first mode that failed validation, which may be in another tab or collapsed.
  function revealError(errors: string[]) {
    const match = errors.map((err) => err.match(/^(modes|custom_match_modes|team_match_modes)\[(\d+)\]/)).find(Boolean)
    if (!match) return
    const [tab, drafts] = match[1] === 'modes' ? ['solo' as const, soloMatchModes]
      : match[1] === 'custom_match_modes' ? ['custom' as const, customMatchModes] : ['team' as const, teamMatchModes]
    setModeTab(tab)
    const uid = drafts[Number(match[2])]?.uid
    if (uid !== undefined) setModeOpen(uid, true)
  }

  function updateMode(index: number, patch: Partial<ModeDraft> & { solo_mode_id?: string }) {
    setModes((current) => current.map((mode, i) => (i === index ? { ...mode, ...patch } : mode)))
  }

  function renderAlgorithmConfig(mode: ModeDraft, index: number) {
    const schema = selectSchema(mode, schemas)
    if (!schema) return null
    const groups = new Map<string, AlgorithmField[]>()
    for (const def of schema.fields) {
      if (fieldVisible(mode, def, schema)) groups.set(def.group, [...(groups.get(def.group) ?? []), def])
    }
    return Array.from(groups, ([group, fields]) => (
      <fieldset key={group} className="mode-card">
        <legend>{group}</legend>
        <div className="grid-3">
          {fields.map((def) => <AlgorithmInput key={def.key} def={def} value={fieldValue(mode, def)}
            onChange={(value) => updateMode(index, {
              algorithm_config: { ...mode.algorithm_config, [def.key]: value },
            })} />)}
        </div>
      </fieldset>
    ))
  }

  function addMode() {
    const next = defaultMode()
    if (editingCustomMatches || editingTeamMatches) next.ready_check_timeout_sec = 30
    if (editingTeamMatches) next.algorithm = teamMatchSchemas[0]?.id ?? ''
    next.mode_id = ''
    next.display_name = ''
    const draft = toDraft(next)
    setModes((current) => [...current, draft])
    setModeOpen(draft.uid, true)
  }

  function removeMode(index: number) {
    setModes((current) => current.filter((_, i) => i !== index))
  }

  function submit(event: FormEvent) {
    event.preventDefault()
    const errors: string[] = []
    const gameCodeLength = runeLength(gameCode.trim())
    if (gameCodeLength < 1 || gameCodeLength > 255) errors.push('game_code: length must be 1 to 255')
    const nameLength = runeLength(name.trim())
    if (nameLength < 1 || nameLength > 100) errors.push('name: length must be 1 to 100')
    const checked = validateModes(soloMatchModes, soloMatchSchemas, 'modes')
    const checkedCustomMatches = validateModes(customMatchModes, customMatchSchemas, 'custom_match_modes')
    errors.push(...checked.errors, ...checkedCustomMatches.errors)
    const checkedTeamMatches = validateModes(teamMatchModes, teamMatchSchemas, 'team_match_modes')
    errors.push(...checkedTeamMatches.errors)
    const teamModes = checkedTeamMatches.modes.map(({ ready_check_enabled: _ready, ...mode }, index) => {
      const linked = teamMatchModes[index]?.solo_mode_id ?? ''
      if (!checked.modes.some((solo) => solo.mode_id === linked)) errors.push(`team_match_modes[${index}].solo_mode_id: Team Match requires a linked Solo Match mode.`)
      return { ...mode, solo_mode_id: linked }
    })
    setClientErrors(errors)
    if (errors.length > 0) return revealError(errors)

    const body: GameInput = {
      game_code: gameCode.trim().toLowerCase(),
      name: name.trim(),
      description,
      status,
      modes: checked.modes,
      custom_match_modes: checkedCustomMatches.modes,
      team_match_modes: teamModes,
    }
    onSubmit(body)
  }

  return (
    <form className="form" onSubmit={submit} noValidate>
      <fieldset className="form-fields">
      <fieldset className="form-fields" disabled={readOnly}>
      <div className="grid-2">
        {!creating && (
          <label>
            Game ID
            <input value={initial.game_id} readOnly disabled />
          </label>
        )}
        <label>
          Game name
          <input value={name} onChange={(e) => setName(e.target.value)} />
        </label>
        <label>
          Game code
          <input value={gameCode} onChange={(e) => setGameCode(e.target.value.toLowerCase())} maxLength={255} />
          <small>Unique, stored in lower case. Game Clients and the User Service use this code.</small>
        </label>
        <label>
          Status
          <select value={status} onChange={(e) => setStatus(e.target.value as GameStatus)}>
            <option value="enabled">Enabled</option>
            <option value="disabled">Disabled</option>
          </select>
        </label>
        <label>
          Description
          <input value={description} onChange={(e) => setDescription(e.target.value)} />
        </label>
      </div>

      </fieldset>

      <div className="segmented" role="tablist" aria-label="Mode type">
        {([['solo', 'Solo Match', soloMatchModes], ['custom', 'Custom Match', customMatchModes], ['team', 'Team Match', teamMatchModes]] as const).map(
          ([id, label, drafts]) => (
            <button key={id} type="button" role="tab" aria-selected={modeTab === id} aria-controls="game-mode-panel"
              onClick={() => setModeTab(id)}>{label} ({drafts.length})</button>
          ))}
      </div>
      <div id="game-mode-panel" role="tabpanel">
      <fieldset className="form-fields" disabled={readOnly}>
      <div className="section-header">
        <h3>Modes ({modes.length})</h3>
        <button type="button" className="button small" onClick={addMode} disabled={modes.length >= 50}>
          + Add mode
        </button>
      </div>

      {modes.map((mode, index) => (
        <details className="mode-card" key={mode.uid} open={openModes.has(mode.uid)}
          onToggle={(event) => setModeOpen(mode.uid, event.currentTarget.open)}>
          <summary>
            {mode.display_name || 'New mode'}
            <StatusBadge status={mode.enabled ? 'enabled' : 'disabled'} />
            <span className="muted small">{[mode.mode_id, selectSchema(mode, schemas)?.name].filter(Boolean).join(' · ')}</span>
          </summary>
          <div className="mode-body">
          <div className="grid-3">
            <label>
              mode_id
              <input value={mode.mode_id} onChange={(e) => updateMode(index, { mode_id: e.target.value })} />
            </label>
            <label>
              Display name
              <input value={mode.display_name} onChange={(e) => updateMode(index, { display_name: e.target.value })} />
            </label>
            <div className="checkbox-group">
              <label className="checkbox">
                <input type="checkbox" checked={mode.enabled} onChange={(e) => updateMode(index, { enabled: e.target.checked })} />
                Enable mode
              </label>
              {!editingTeamMatches && !editingCustomMatches && <label className="checkbox">
                <input
                  type="checkbox"
                  checked={mode.ready_check_enabled}
                  onChange={(e) => updateMode(index, { ready_check_enabled: e.target.checked })}
                />
                Ready check
              </label>}
            </div>
            <label>
              Ready check timeout (seconds)
              <input type="number" min={5} max={60} value={mode.ready_check_timeout_sec}
                onChange={(event) => updateMode(index, { ready_check_timeout_sec: event.target.value })} />
            </label>
            {editingTeamMatches && <label>
              Solo Match mode
              <select value={teamMatchModes[index].solo_mode_id ?? ''} onChange={(event) => updateMode(index, { solo_mode_id: event.target.value })}>
                <option value="">Select a mode</option>
                {soloMatchModes.map((solo, i) => <option key={i} value={solo.mode_id}>{solo.display_name || solo.mode_id}</option>)}
              </select>
            </label>}
            <label>
              Matchmaking algorithm
              <select value={selectSchema(mode, schemas)?.id ?? mode.algorithm}
                onChange={(event) => updateMode(index, { algorithm: event.target.value, algorithm_config: {} })}
                disabled={schemas.length === 0}>
                {!selectSchema(mode, schemas) && <option value={mode.algorithm}>{mode.algorithm || 'Loading'}</option>}
                {schemas.map((schema) => <option key={schema.id} value={schema.id}>{schema.name}</option>)}
              </select>
            </label>
          </div>
          {renderAlgorithmConfig(mode, index)}
          <div className="actions actions-end">
            <button type="button" className="button small danger" onClick={() => removeMode(index)}>
              Remove mode
            </button>
          </div>
          </div>
        </details>
      ))}

      </fieldset>
      </div>

      {clientErrors.length > 0 && (
        <Notice tone="bad">
          <ul className="error-list">
            {clientErrors.map((err) => (
              <li key={err}>{err}</li>
            ))}
          </ul>
        </Notice>
      )}
      <ErrorMessage message={apiError} />
      {schemaError && <div>
        <ErrorMessage message={schemaError} />
        <button type="button" className="button" onClick={() => {
          setSchemaError('')
          setSchemaAttempt((attempt) => attempt + 1)
        }}>Reload algorithms</button>
      </div>}

      {!readOnly && (
        <div className="actions save-bar">
          <button type="submit" className="button primary" disabled={busy || soloMatchSchemas.length === 0 || customMatchSchemas.length === 0 || teamMatchSchemas.length === 0}>
            {busy ? 'Saving…' : submitLabel}
          </button>
          {onCancel && (
            <button type="button" className="button" onClick={onCancel} disabled={busy}>
              Cancel
            </button>
          )}
        </div>
      )}
      </fieldset>
    </form>
  )
}
