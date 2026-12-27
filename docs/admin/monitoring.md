# Overview, Ping and audit

[← Admin page guide](../admin.md)

## Overview

Path: `/`. Refreshes every 5 seconds.

It shows:

- Players queued, matches created, total servers, servers in cooldown and games.
- Servers by status.
- Queued players by game, mode and region, with the longest wait.
- Servers in cooldown and when it ends.

## Ping a server

Monitoring lives on the **Game Servers** page (`/servers`) and each game's **Servers** tab. There is no separate monitoring page; `/monitoring` redirects to `/servers`.

Every Admin with read access can **Ping** a server, from the last table column or the detail drawer. The result appears in a dialog; closing it discards the result.

Each account shares a 5 second wait between **Ping** and **Ping again** across all servers. The API keeps it in Redis and answers HTTP `429` with `Retry-After` while waiting is needed. It applies across tabs and devices; tabs in one browser sync the countdown through `localStorage`.

Pinging calls `POST /api/admin/servers/{server_id}/ping`. The check is saved and audited as `server.ping`. When an account with write access pings, the **Unresponsive** state is updated and a success clears the cooldown. Read-only accounts only see the result; **Unresponsive** and cooldown are unchanged.

## Audit log

Path: `/audit-logs`.

Records changing actions, newest first, loading more as you scroll. **Filters** narrows by actor type, action, target type, target and date range.

Actors are `admin`, `game_server` and `system`. Target types are `admin_user`, `game`, `registration_key` and `server`.

Recorded actions include sign-in, failed sign-in, sign-out, password change, Admin account registration and management, game create, update and delete, Registration Key create and revoke, server create, update, delete, approve and ping, self-registration and deregistration.

**View** on a row shows the data before and after. The log never contains passwords, Registration Keys or their hashes.
