# Capacity and bottlenecks

[← Scaling and multi-host deployment](../scaling.md)

No performance figures have been published. This page lists the limits that follow from the source code, so you know what to measure in load tests.

## Redis connections

Usually the first limit reached.

- Each searching player holds **a dedicated Pub/Sub connection** to Redis for the result.
- Each player in a team or Custom Match room holds one more to follow it.
- Pub/Sub connections are outside the Redis client's normal pool.

Estimate: `connections ≈ searching players + players in rooms and teams + each instance's pool + om-core`.

Redis defaults to `maxclients 10000`. Near that, raise `maxclients` and the Redis file descriptor limit (`ulimit -n`), and check connection limits on managed Redis:

```yaml
command: ['sh', '-c', 'exec redis-server --appendonly yes --maxclients 50000 --requirepass "$$REDIS_PASSWORD"']
ulimits:
  nofile: 65536
```

## Matchmaking loop

Each cycle `director` reads **every waiting ticket** from Redis, once while matching and once while sweeping timeouts. It then calls `mmf` for each `(game_id, mode, region)` queue in turn and allocates each match sequentially.

Consequences:

- Cycle time grows with waiting tickets, queues and matches to allocate.
- Network latency between `director` and Redis is multiplied by the ticket count. Keep `director`, `om-core`, `mmf` and Redis **close together, with low latency**.
- A slow `accept` slows the whole cycle.
- One `director` does all the work. When it cannot keep up, the options are a faster machine and lower latency, or several independent clusters (each with its own Redis, PostgreSQL and address for a group of games or regions).

## PostgreSQL

`frontend`, `admin`, `director` and `mmf` each open a pool, by default up to `max(4, CPUs)` connections per instance. Tune in `DATABASE_URL`:

```text
postgres://mm_user:<password>@10.0.0.10:5432/matchmaking?sslmode=require&pool_max_conns=10
```

`instances × pool_max_conns` must stay below PostgreSQL's `max_connections` (default 100), leaving room for administration and backups. `director` holds a transaction during `accept`, so a small pool makes other work wait.

## Redis memory and durability

- Keep AOF on.
- Set `maxmemory-policy noeviction`. Redis holds tickets and locks, so eviction corrupts state.
- Alert above about 70% of the limit.
- Never run `FLUSHDB` or `FLUSHALL`.

## frontend

Usage grows with open WebSockets: memory, file descriptors and a Redis connection per searching player. Set a large enough `ulimit -n` on `frontend` and the load balancer. Each instance also sweeps abandoned or expired Custom Match rooms every 5 seconds.

## Metrics to watch

The application has no metrics endpoint. Collect from the infrastructure:

| What | How |
|---|---|
| Redis connections | `redis-cli info clients` (`connected_clients`), `info stats` (`rejected_connections`) |
| Redis memory and latency | `redis-cli info memory`, `redis-cli --latency` |
| Waiting tickets | `redis-cli zcard mm:tickets:waiting` |
| Matches created | Admin Overview page, or `redis-cli get mm:stats:matches_created_total` |
| PostgreSQL connections | `SELECT count(*) FROM pg_stat_activity;` |
| Service health | `GET /readyz` on each instance |
| Errors | JSON logs on stdout. Watch `matchmaking cycle failed`, `invoke matchmaking functions failed`, `renew matchmaking ticket failed` |

## Load testing

Simulate clients opening WebSockets with [`mm.v1`](../game-client/protocol/README.md), ramp concurrency and record: time from `queued` to `match_found`, `connected_clients`, CPU of `director`, `om-core` and Redis. Set `RATE_LIMIT_IP_PER_MIN=0` (disabled) in the test environment if all simulated clients share one IP.
