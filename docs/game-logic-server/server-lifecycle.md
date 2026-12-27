# Server lifecycle and states

[← Game Logic Server guide](../game-logic-server.md)

```mermaid
stateDiagram-v2
    [*] --> Pending: register
    Pending --> Online: verify returns 204
    Online --> Offline: offline, stop, reset
    Offline --> Online: online
    Online --> Unresponsive: failed call
    Unresponsive --> Online: online or successful Ping
    Online --> [*]: deregister
    Offline --> [*]: deregister
```

A server receives matches only when it is **approved**, **online**, **not unresponsive**, **not drained**, not on cooldown, and its `game_id` and `region` match. Candidates are tried in `server_id` order.

| State | Set by | Cleared by |
|---|---|---|
| Online | Successful verify, `online` | `offline`, acknowledged stop or reset |
| Unresponsive | A failed Accept, a connection failure or timeout on a call to your server, `offline`, stop, reset | `online`, or a successful Ping by an operator with write access |
| Cooldown | An Accept answered with an error | Expires after `SERVER_COOLDOWN_SEC`; also cleared by `online` or Ping |
| Drained | Operator drain | Acknowledged resume |

There are no heartbeats. A dead server is noticed only when a call to it fails.

## Startup and shutdown

| Event | Call |
|---|---|
| First ever start | [register](api/matchmaking/register.md) |
| Later starts, when ready | [online](api/matchmaking/online.md) with the stored `server_secret` |
| Planned shutdown | [offline](api/matchmaking/offline.md), after or while [reporting](api/matchmaking/match-end.md) running matches |
| Decommissioning | [deregister](api/matchmaking/deregister.md) |

Ping and start never set a server online by themselves. A client that used `deregister` for graceful shutdown should use `offline` instead.
