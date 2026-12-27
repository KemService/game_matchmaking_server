# Drain (stop taking new matches)

[← Game Logic Server guide](../../../game-logic-server.md) · [Error codes](../../../error-codes.md)

`POST <drain_url>`

| | |
|---|---|
| Direction | Admin API → Game Logic Server |
| Authentication | `Authorization: Bearer <server_secret>` |
| URL | `drain_url` |
| Timeout | `HEALTHCHECK_TIMEOUT_MS`, default 1500 ms |
| Redirects | Not followed |

## When

An operator pauses the server.

## Request

```http
POST /drain HTTP/1.1
Host: game.example.com
Authorization: Bearer Qw8eR2tY6uI0oP4aS9dF3gH7jK1lZ5xC8vB2nM6qW0e
Content-Type: application/json

{}
```

## What to do

Stop accepting new matches (answer Accept with `DRAINING`). Keep running matches, including reconnects. Handle a repeated command safely.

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

Matchmaking has already stopped allocating before it sends this. If the call fails, times out or is redirected, the server stays paused on the Matchmaking side and the operator can send it again.
