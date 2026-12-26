import { ServersPanel } from '../components/ServersPanel'
import { useLocation } from '../router'

export function Servers() {
  const location = useLocation()
  const params = new URLSearchParams(location.split('?')[1] ?? '')
  const unresponsiveParam = params.get('unresponsive')
  const initialUnresponsive = unresponsiveParam === 'true' || unresponsiveParam === 'false' ? unresponsiveParam : ''
  const initialServerID = params.get('server_id') ?? ''

  return (
    <div>
      <div className="page-header">
        <h1>Game Servers</h1>
      </div>
      <ServersPanel
        key={`${initialUnresponsive}|${initialServerID}`}
        initialUnresponsive={initialUnresponsive}
        initialServerID={initialServerID}
      />
    </div>
  )
}
