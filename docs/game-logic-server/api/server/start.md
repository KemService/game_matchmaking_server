# Start

[← Game Logic Server guide](../../../game-logic-server.md) · [Error codes](../../../error-codes.md)

`POST <start_url>`

| | |
|---|---|
| Direction | Admin API → Game Logic Server |
| Authentication | `Authorization: Bearer <server_secret>` |
| URL | `start_url` |
| Timeout | `HEALTHCHECK_TIMEOUT_MS`, default 1500 ms |
| Redirects | Not followed |

## When

Optional. An operator starts the game logic of an offline server.

## Request

```http
POST /start HTTP/1.1
Host: game.example.com
Authorization: Bearer Qw8eR2tY6uI0oP4aS9dF3gH7jK1lZ5xC8vB2nM6qW0e
Content-Type: application/json

{}
```

## What to do

Start the game logic. Handle a repeated command safely.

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

**The action failed**

```http
HTTP/1.1 500 Internal Server Error
Content-Type: application/json

{"success":false,"error_code":"INTERNAL_ERROR","error_message":"failed","data":null}
```

Acknowledging does not set the server online: call [online](../matchmaking/online.md) when ready. Without `start_url` the action is not offered.
