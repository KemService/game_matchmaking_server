# Architecture when scaling

[← Scaling and multi-host deployment](../scaling.md)

## Multi-instance diagram

```mermaid
flowchart LR
    client["Game Client"] -->|wss| lb["Load balancer"]
    lb --> f1["frontend 1"]
    lb --> f2["frontend N"]
    f1 & f2 -->|gRPC| om["om-core"]
    d["director<br/>(1 active, 1 standby)"] -->|gRPC| om
    om -->|gRPC| mmf["mmf"]
    f1 & f2 & d & om & mmf --> redis[("Redis")]
    f1 & f2 & d & mmf --> pg[("PostgreSQL")]
    admin["admin"] --> redis
    admin --> pg
    d & admin & f1 & f2 -->|HTTP| gs["Game Logic Server"]
    client -.->|join_token| gs
```

## Which services replicate

| Service | State lives in | Multiple instances | Notes |
|---|---|---|---|
| `frontend` | WebSocket connections in memory; tickets and rooms in Redis | Yes, horizontally | No sticky sessions needed |
| `director` | Redis | Standby only | A Redis lock lets one instance run each cycle |
| `admin` | Sessions and rate limits in Redis; data in PostgreSQL | Yes | Migrations use an advisory lock; creating the root account tolerates concurrency |
| `mmf` | Configuration cache | Possible; needs gRPC load balancing | |
| `om-core` | Redis, plus an in-memory ticket cache | Supported by Open Match 2, not tested with this project | See below |
| Redis | Temporary state and tickets | One primary | No Cluster or Sentinel, see [limits](operations.md#current-limits) |
| PostgreSQL | Durable data | One primary | |

### frontend

Each WebSocket stays on one instance for its lifetime, so the load balancer only spreads new connections. Match results travel from `director` through Redis Pub/Sub to the instance holding the player. Teams and Custom Match rooms are also in Redis, so members may be on different instances.

Rate limit counters are in Redis, so `RATE_LIMIT_IP_PER_MIN` and `RATE_LIMIT_USER_PER_MIN` apply across all instances.

### director

Each cycle `director` must take the lock `mm:director:cycle_lock` before matching. A second instance therefore mostly waits and takes over when the first dies. More directors do not make matching faster, and queues cannot currently be split by game or region between instances.

The cycle lock's TTL is 2 × `DIRECTOR_INTERVAL_MS` and is not renewed. A longer cycle can let two instances run at once. The ticket state transition in Redis prevents a ticket from being allocated twice, but it is a sign to review load.

### mmf and om-core

gRPC uses long-lived HTTP/2 connections. A TCP (L4) load balancer balances connections, so each caller tends to send everything to one backend. Balancing per request needs a gRPC-aware (L7) proxy.

Start with **one** `om-core`. The [open-match2](https://github.com/googleforgames/open-match2) documentation describes several instances sharing one Redis, synchronised through Redis Streams with eventual consistency. It does not say what happens when a ticket created on one instance is activated on another before synchronisation. `frontend` does these two steps back to back, so test carefully before running several.

`mmf` holds no state beyond the configuration cache. With one `om-core` and one active `director`, one `mmf` is usually enough; a second is mainly for redundancy.

## Connections between hosts

The stock `docker-compose.yml` uses service names (`redis`, `postgres`, `om-core`, `mmf`), which resolve only inside one host's Docker network. When splitting hosts, use private IPs or internal DNS.

| Variable | Set on | Points to | Default port |
|---|---|---|---|
| `REDIS_ADDR` | `frontend`, `admin`, `director`, `mmf` | Redis | 6379 |
| `OM_REDIS_WRITE_HOST`, `OM_REDIS_READ_HOST` (and `_PORT`) | `om-core` | The same Redis | 6379 |
| `DATABASE_URL` | `frontend`, `admin`, `director`, `mmf` | PostgreSQL | 5432 |
| `OM_CORE_ADDR` | `frontend`, `director` | `om-core` | 50581 |
| `MMF_ADDR` | `director` | `mmf`. This address is sent to `om-core`, so it must resolve **from the `om-core` host** | 50502 |

Also:

- `director`, `frontend` (when allocating a Custom Match) and `admin` all call Game Logic Servers over HTTP. Every host running them must reach `health_url`, `accept_url` and the control URLs.
- Game Logic Servers must reach the `admin` server API. Set `ADMIN_API_ADVERTISED_URL` to the address they see.
- `client_host` returned by a game server must be reachable by players, not a Docker or cluster internal IP.
- Synchronise clocks (NTP) on every host. Queue time, ticket expiry and `join_token` expiry are compared on the local clock.
- Open ports 6379, 5432, 50581, 50502, 9102 and 9103 only on the private network. gRPC to `om-core` and `mmf` has no TLS or authentication.

## Settings that must match

| Variable | Reason |
|---|---|
| `REDIS_USERNAME`, `REDIS_PASSWORD`, `REDIS_DB=0`, `DATABASE_URL` | All services must see the same data |
| `DEFAULT_REGION` | Clients and servers sending no `region` must share a queue |
| `TICKET_STATE_TTL_SEC` | Used by `frontend` and `director`; `OM_CACHE_TICKET_TTL_MS` must be at least this × 1000 |
| `ACCEPT_TIMEOUT_MS`, `HEALTHCHECK_TIMEOUT_MS`, `SERVER_COOLDOWN_SEC` | Allocation must behave the same everywhere |
| `REGISTRATION_ALLOWED_CONTROL_CIDRS` | Checked by `admin`, `frontend` and `director`. A service without it accepts any address |
| `AUTH_MODE`, `USER_SERVICE_*`, `WS_*`, `RATE_LIMIT_*` | Players must be treated the same on every `frontend` |

All instances in a cluster should run the same image version.
