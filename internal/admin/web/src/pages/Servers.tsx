import { ServersPanel } from '../components/ServersPanel'

export function Servers() {
  return (
    <div>
      <div className="page-header">
        <h1>Máy chủ game</h1>
      </div>
      <section className="card">
        <ServersPanel />
      </section>
    </div>
  )
}
