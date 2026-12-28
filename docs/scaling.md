# Scaling and multi-host deployment

Use these pages when you need to serve more players, run several instances of a service, or place services on different machines. For a single machine see [Installation and operation](getting-started.md).

> The multi-host and Kubernetes examples are written from the current source code. They have not been load tested or run on multi-host infrastructure. Try them in staging before production.

## Contents

- [Architecture when scaling](scaling/architecture.md): which services replicate, cross-host connections, settings that must match.
- [Capacity and bottlenecks](scaling/capacity.md): resources to plan and metrics to watch.
- [Docker Compose on several hosts](scaling/multi-host-compose.md): full example with Nginx.
- [Kubernetes](scaling/kubernetes.md): sample manifests.
- [Operations, failures and limits](scaling/operations.md): upgrades, recovery, what is not supported, production checklist.

## Scaling path

Scale one step at a time, moving on only when measurements say so.

| Step | Change | Reason |
|---|---|---|
| 1 | One host with the provided `docker-compose.yml` | Simplest |
| 2 | Move PostgreSQL and Redis to their own host or a managed service | Separate data from application processes; own backups and resources |
| 3 | Several `frontend` instances behind a load balancer | `frontend` holds player WebSockets and is the easiest to replicate |
| 4 | A standby `director` and `admin` | Less downtime when a host dies. Does not raise matching throughput |
| 5 | More resources for Redis, `director`, `om-core` | The shared parts, see [bottlenecks](scaling/capacity.md) |
