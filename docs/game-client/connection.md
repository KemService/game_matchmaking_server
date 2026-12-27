# Connection

[← Game Client guide](../game-client.md)

## Connect

| Setting | Value |
|---|---|
| Local URL | `ws://127.0.0.1:8080/ws/matchmaking` |
| Production URL | `wss://<host>/ws/matchmaking` |
| Port | `FRONTEND_PORT`, default `8080` |
| Subprotocol | `mm.v1` (required) |
| Frames | Binary only |

Handshake:

```http
GET /ws/matchmaking HTTP/1.1
Host: 127.0.0.1:8080
Upgrade: websocket
Connection: Upgrade
Sec-WebSocket-Version: 13
Sec-WebSocket-Key: <key>
Sec-WebSocket-Protocol: mm.v1
```

```http
HTTP/1.1 101 Switching Protocols
Sec-WebSocket-Protocol: mm.v1
```

Without `mm.v1`:

```http
HTTP/1.1 400 Bad Request
Content-Type: application/json; charset=utf-8

{"success":false,"error_code":"UNSUPPORTED_VERSION","error_message":"a supported WebSocket subprotocol is required","data":null}
```

If `WS_ALLOWED_ORIGINS` is not `*`, browser clients must connect from a listed `Origin`.

## Limits and timeouts

| Situation | Behaviour |
|---|---|
| Frame larger than `WS_MAX_MESSAGE_BYTES` (default 4096) | Closed with `1009` |
| Idle for `WS_IDLE_TIMEOUT_SEC` (default 30) while not queued, in a team, in a room or holding a match | Closed with `1008` |
| [`authenticate`](protocol/commands/authenticate.md) not completed within `WS_AUTH_TIMEOUT_SEC` (default 10) of connecting | Closed with `1008`. `PING` does not extend this |
| Server shutting down | Closed with `1001`; queued tickets are cancelled |

A `PING` or any room or team command resets the idle timer once the connection is authenticated. Send `PING` every 10 to 15 seconds if your player may sit on a menu.

## Disconnecting

The server does not keep your session. When the connection closes or the network drops:

| You were | What happens |
|---|---|
| Queued | The ticket is cancelled and the player's slot is freed |
| In a team | You leave; a running search is cancelled for the whole team |
| In a Custom Match room | You leave with reason `disconnected`; a new host is chosen if needed |
| Holding `match_found` | The match is unaffected; connect to the Game Logic Server |

To continue after a reconnect, start again: search, join by invite code, or create a room.

With `AUTH_MODE=disabled`, every connection gets a new anonymous `user_id`.
