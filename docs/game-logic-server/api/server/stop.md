# Stop

[← Game Logic Server guide](../../../game-logic-server.md) · [Error codes](../../../error-codes.md)

`POST <stop_url>`

| | |
|---|---|
| Direction | Admin API → Game Logic Server |
| Authentication | `Authorization: Bearer <server_secret>` |
| URL | `stop_url` |
| Timeout | `HEALTHCHECK_TIMEOUT_MS`, default 1500 ms |
| Redirects | Not followed |

## When

Optional. An operator stops the game logic of an online server.

## Request

```http
POST /stop HTTP/1.1
Host: game.example.com
Authorization: Bearer Qw8eR2tY6uI0oP4aS9dF3gH7jK1lZ5xC8vB2nM6qW0e
Content-Type: application/json

{}
```

## What to do

Stop the game logic but keep the control API reachable. Handle a repeated command safely.

## Response

Answer after the action is done, either:

```http
HTTP/1.1 204 No Content
```

or:

```http
HTTP/1.1 200 OK
Content-Type: application/json

{"success":true,"error_code":"","error_message":"","data":null}
```

## Errors you return

**Wrong or missing secret**

```http
HTTP/1.1 401 Unauthorized
Content-Type: application/json

{"success":false,"error_code":"UNAUTHORIZED","error_message":"invalid credential","data":null}
```

**A running match cannot be ended safely**

```http
HTTP/1.1 409 Conflict
Content-Type: application/json

{"success":false,"error_code":"INVALID_REQUEST","error_message":"match in progress","data":null}
```

Before calling, the Admin API reads [health](health.md) and asks the operator to confirm if matches, players or bots are present. After you acknowledge, the server is offline and `unresponsive`; the drain flag is unchanged. A `/online` call you made after the command started is kept.
