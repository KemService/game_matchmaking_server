import { ServersPanel } from '../components/ServersPanel'
import { useLocation } from '../router'

export function Servers() {
  const location = useLocation()
  const params = new URLSearchParams(location.split('?')[1] ?? '')
  const unresponsiveParam = params.get('unresponsive')
  const initialUnresponsive = unresponsiveParam === 'true' || unresponsiveParam === 'false' ? unresponsiveParam : ''
  const initialServerID = params.get('server_id') ?? ''

  return (
    <ServersPanel
      key={`${initialUnresponsive}|${initialServerID}`}
      heading="Game Servers"
      initialUnresponsive={initialUnresponsive}
      initialServerID={initialServerID}
    />
  )
}
