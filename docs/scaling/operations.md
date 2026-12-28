# Operations, failures and limits

[← Scaling and multi-host deployment](../scaling.md)

## Upgrading

1. Read the [changelog](../../CHANGELOG.md): it says whether the database must be recreated. Back up PostgreSQL.
2. Update `admin` first so migrations run.
3. Update `mmf` and `director`.
4. Update `frontend` one instance at a time.

A stopping `frontend` closes every WebSocket with `1001` (going away) and cancels that instance's waiting tickets. **Game Clients must reconnect and search again**; handle this code in the client. Remove the instance from the load balancer first so new connections do not reach it. Give the container at least 20 seconds to stop (shutdown waits up to 15); with Compose use `docker compose stop -t 30`.

Running old and new versions together is not guaranteed to be compatible. If a release changes Redis data or the schema, plan a short outage instead of a rolling update.

## When a component fails

| Component | Impact | Recovery |
|---|---|---|
| One `frontend` | Its players disconnect | Clients reconnect elsewhere. Abandoned Custom Match rooms are cleaned by the other instances |
| `director` | No new matches | A standby takes over when the lock expires. Without one, restart it |
| `om-core` | No tickets or matching | Restart; keep `restart: unless-stopped` |
| `mmf` | No new matches | Restart |
| `admin` | No administration or server registration. Matching continues | Restart |
| Redis | All matchmaking stops. `om-core` exits when Redis is lost | Restore Redis, let services restart, check `/readyz` |
| PostgreSQL | Admin sign-in and allocation fail (`director` reads PostgreSQL when choosing servers) | Restore PostgreSQL |
| One game server | `director` tries another; the failed one is marked `unresponsive` | See [server states](../game-logic-server/server-lifecycle.md) |

## Backups

PostgreSQL is the source of truth. Back it up regularly and rehearse restoring:

```bash
docker compose -f compose.data.yml exec -T postgres pg_dump -U mm_user -Fc matchmaking > matchmaking.dump
```

Redis holds only temporary state. The configuration cache is rebuilt from PostgreSQL; tickets, rooms and Admin sessions are lost with Redis data.

Redis or PostgreSQL failover must keep **the same address** (DNS or virtual IP), because the application does not discover a new primary.

## Current limits

Not supported in the code today; they need code changes.

| Limit | Infrastructure workaround |
|---|---|
| Go services do not connect to Redis over TLS | Keep Redis on a private network; use a VPN (e.g. WireGuard) over untrusted networks |
| No Redis Sentinel or Cluster | One primary with failover behind a fixed address |
| gRPC to `om-core` and `mmf` has no TLS or authentication | Private network, firewall, NetworkPolicy |
| `director` does not share load between instances | Faster machine and lower latency, or independent clusters |
| No application metrics endpoint | Collect from Redis, PostgreSQL, logs and `/readyz` |
| No multi-region deployment sharing one cluster | One cluster per region; clients pick the address |

PostgreSQL supports TLS through `sslmode` in `DATABASE_URL`.

## Production checklist

- [ ] All sample passwords and secrets changed.
- [ ] Redis, PostgreSQL, `om-core`, `mmf` and `director` are unreachable from the Internet.
- [ ] Game Clients use `wss://`.
- [ ] `TRUST_PROXY_HEADERS` matches the topology and the proxy overwrites `X-Forwarded-For`.
- [ ] `WS_ALLOWED_ORIGINS` is not `*` for browser clients.
- [ ] `AUTH_MODE=enabled` if client data must not be trusted.
- [ ] `REGISTRATION_ALLOWED_CONTROL_CIDRS` set on `admin`, `frontend` and `director`.
- [ ] `ADMIN_COOKIE_SECURE=true` when Admin is served over HTTPS.
- [ ] `OM_CORE_IMAGE` pinned by digest.
- [ ] `maxclients`, `ulimit` and `max_connections` sized for expected load.
- [ ] NTP runs on every host.
- [ ] PostgreSQL restore rehearsed and each component's failure tried.
- [ ] Load tested in staging.
