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
        <h1>Máy chủ game</h1>
      </div>
      <section className="card">
        <ServersPanel
          key={`${initialUnresponsive}|${initialServerID}`}
          initialUnresponsive={initialUnresponsive}
          initialServerID={initialServerID}
        />
      </section>
    </div>
  )
}
