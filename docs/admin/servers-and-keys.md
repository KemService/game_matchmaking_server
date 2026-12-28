# Game servers and Registration Keys

[← Admin page guide](../admin.md)

## Registration Keys

A Registration Key lets a Game Logic Server register itself. Keys are managed in the **Registration Keys** tab of a game.

The **Game Logic Server API** section in the same tab has copy buttons for the five URLs: register, online, offline, match-end and deregister. They are the same for every game.

When creating a key:

- Name: optional, up to 100 characters.
- Region: empty means any region; otherwise the key works only for that region.
- Auto-approve: Matchmaking calls the [verify API](../game-logic-server/api/server/verify.md) after saving the registration. The server is approved only after it answers `204 No Content`. When off, the server waits for an Admin.

The full key is shown once, in the **New Registration Key** dialog with a copy button. Afterwards the list shows only its beginning and last 4 characters.

The list shows name, region, auto-approve, creator, creation date, last use and status.

Revoking a key stops new registrations with it. Servers already registered are unaffected.

How servers use the key: [Game Logic Server guide](../game-logic-server.md).

## Game servers

The **Game Servers** page and the **Servers** tab of a game share one table: Server ID, game name, region, status and **Ping**. Click a row for the drawer with game_id, cooldown, unresponsive time and controls. The table loads more as you scroll; **Filters** narrows by game_id (Game Servers page only), region, status and unresponsive. Servers are created and updated only through [registration](../game-logic-server/api/matchmaking/register.md); the Admin API has no create or update endpoint for server information.

- **Ping** (any Admin) shows time, result, latency, HTTP status, error, health status and counts of matches, players and bots with limits. **Ping** and **Ping again** share a [5 second wait per account](monitoring.md#ping-a-server). With write access, a success clears **Unresponsive** and the allocation cooldown; a connection failure or timeout sets **Unresponsive** and blocks new matches. Read-only pings change nothing. Online/offline is unchanged. A verified server reports itself back with [`online`](../game-logic-server/api/matchmaking/online.md).
- The drawer has two confirmed switches (**Server approved**, **Accept new matches**) and **Game config**, **Start**, **Stop**, **Reset** and **Delete server**.
- **Server approved** calls `POST /api/admin/servers/{server_id}/approve` with `{"is_approved":true}` to approve or `false` to revoke. It does not change the drain flag.
- **Accept new matches** is on when `admission_paused=false`. Only online, approved, not paused, eligible servers receive matches. Servers pending verification receive none.

### Admission and configuration API

Paths are relative to `/api/admin/servers/{server_id}`. All four need an Admin session with write access. Send `X-Requested-With: XMLHttpRequest` when changing data.

| Method | Path | `data` on HTTP 200 |
|---|---|---|
| POST | `/drain` | Server info with `admission_paused=true` |
| POST | `/resume` | Server info with `admission_paused=false` |
| GET | `/config` | The editable JSON object |
| PATCH | `/config` | Field `config` with the complete configuration the game returned after saving, unchanged keys included |

The two POST calls need no body, work only when online and may be repeated; other states return 409. After a successful drain the Director sends no more allocations even with a stale cache; a request already in flight may finish. Running matches, players with a room and reconnects are unaffected. If the Redis sync fails after the PostgreSQL write, re-read the state and repeat the command.

Pausing blocks allocation before the game is called. Resuming waits for the game's acknowledgement before allocating.

While a server is offline, the configuration API returns 409. In the Game config dialog, edit the JSON and choose **Save configuration**. Only changed top-level keys are sent; removing a key from the JSON does not delete it. See the [config contract](../game-logic-server/api/server/update-config.md). A 502 or 504 after PATCH can happen after the game saved; read again before resending.

Apply all migrations in `migrations/`. Each allocation attempt holds a shared lock on the server row in PostgreSQL for the whole accept request. Watch wait times and connection counts under load.

## Controlling a Game Logic Server

These POST calls need write access and the matching URL. A missing URL or wrong state returns 409; success returns 204.

| Call | Requires | Afterwards |
|---|---|---|
| `/api/admin/servers/{server_id}/start` | offline | Waits for the server to report [`online`](../game-logic-server/api/matchmaking/online.md) |
| `/api/admin/servers/{server_id}/stop` | online | offline |
| `/api/admin/servers/{server_id}/reset` | online | offline until the server reports online |

Stop and Reset always run a fresh health check. If the three counts cannot be determined, the API returns 502 and blocks the command. If matches, players or bots remain, it returns 409 `SERVER_BUSY`. After the admin confirms, repeat the call with the `confirmed` query parameter set to `details.confirmation`. If the counts changed and the server is still busy, confirm again.

### Retry verification

Manual and automatic approval both call the server's verify API. Without `204 No Content` the server is **Verification pending**. Filter by that status, open the server and choose **Retry verification**. Matchmaking resends the same stored codes. See [verify](../game-logic-server/api/server/verify.md).
