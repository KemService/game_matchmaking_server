import { useCallback, useState } from 'react'
import { Eye, Hash, ScrollText } from 'lucide-react'
import { api } from '../api/client'
import type { AuditLog } from '../api/types'
import { formatTime } from '../components/Feedback'
import { DateRange, FilterButtons, SelectFilter, TextFilter, useFilters } from '../components/filters'
import { Badge, Facts, Modal, PageHeader, Table } from '../components/ui'
import { InfiniteFooter, useInfinite } from '../components/useInfinite'

const actions = [
  'auth.login',
  'auth.login_failed',
  'auth.logout',
  'auth.change_password',
  'game.create',
  'game.update',
  'game.delete',
  'registration_key.create',
  'registration_key.revoke',
  'server.create',
  'server.update',
  'server.delete',
  'server.approve',
  'server.ping',
  'server.auto_register',
  'server.deregister',
  'server.auto_offline',
]

const options = (values: string[]) => values.map((v): [string, string] => [v, v])

function formatDiff(diff: unknown): string {
  if (diff === null || diff === undefined) return ''
  if (typeof diff === 'object' && Object.keys(diff as object).length === 0) return ''
  try {
    return JSON.stringify(diff, null, 2)
  } catch {
    return String(diff)
  }
}

export function AuditLogs() {
  const filters = useFilters()
  const log = useInfinite(
    useCallback((page: number) => api.auditLogs({ ...filters.params, page }), [filters.params]),
    (entry: AuditLog) => entry.id,
  )
  const [selected, setSelected] = useState<AuditLog | null>(null)

  return (
    <>
      <PageHeader icon={ScrollText} title="Audit Log">
        <FilterButtons filters={filters}>
          {(draft) => (
            <>
              <SelectFilter draft={draft} name="actor_type" label="Actor type" options={options(['admin', 'game_server', 'system'])} />
              <SelectFilter draft={draft} name="action" label="Action" options={options(actions)} />
              <SelectFilter draft={draft} name="target_type" label="Target type"
                options={options(['admin_user', 'game', 'registration_key', 'server'])} />
              <TextFilter draft={draft} name="target_id" label="Target ID" icon={Hash} />
              <DateRange draft={draft} label="Date" />
            </>
          )}
        </FilterButtons>
      </PageHeader>

      <Table head={['Time', 'Actor', 'Action', 'Target', 'IP', '']}>
        {log.items.map((entry) => (
          <tr key={entry.id}>
            <td>{formatTime(entry.created_at)}</td>
            <td>{entry.actor_name || '—'}</td>
            <td><Badge>{entry.action}</Badge></td>
            <td>{entry.target_type}<div className="muted truncate" title={entry.target_id}>{entry.target_id}</div></td>
            <td>{entry.ip_address || '—'}</td>
            <td>
              <button type="button" className="button" aria-label={`View record ${entry.id}`} onClick={() => setSelected(entry)}>
                <Eye size={16} />View
              </button>
            </td>
          </tr>
        ))}
      </Table>
      <InfiniteFooter list={log} empty={filters.active ? 'No records match these filters.' : 'No activity yet.'} />
      {selected && <LogDialog log={selected} onClose={() => setSelected(null)} />}
    </>
  )
}

function LogDialog({ log, onClose }: { log: AuditLog; onClose: () => void }) {
  const diff = formatDiff(log.diff)
  return (
    <Modal title={<strong>Audit record · {log.action}</strong>} onClose={onClose} wide>
      <Facts items={[
        ['ID', log.id],
        ['Time', formatTime(log.created_at)],
        ['Actor', log.actor_name || '—'],
        ['Actor type', log.actor_type],
        ['Admin ID', <code>{log.admin_id ?? '—'}</code>],
        ['Target type', log.target_type],
        ['Target ID', <code>{log.target_id || '—'}</code>],
        ['IP address', log.ip_address || '—'],
      ]} />
      <h3>Changes</h3>
      {diff ? <pre className="diff" tabIndex={0} aria-label="Changes">{diff}</pre> : <p className="muted">No changes recorded.</p>}
    </Modal>
  )
}
