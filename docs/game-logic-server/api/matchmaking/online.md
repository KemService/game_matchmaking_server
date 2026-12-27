# Go online

[← Game Logic Server guide](../../../game-logic-server.md) · [Error codes](../../../error-codes.md)

`POST /api/internal/servers/online`

| | |
|---|---|
| Direction | Game Logic Server → Matchmaking (Admin API, default port 8081) |
| Authentication | `Authorization: Bearer <server_secret>` |
| When | Your server is ready after a restart or a reset |
| Request body | None |

## Example

```sh
curl -i -X POST https://matchmaking-admin.example.com/api/internal/servers/online \
  -H "Authorization: Bearer Qw8eR2tY6uI0oP4aS9dF3gH7jK1lZ5xC8vB2nM6qW0e"
```

## Success

```http
HTTP/1.1 204 No Content
```

Sets the server online and clears the `unresponsive` flag and any cooldown, so it can receive matches again (if approved and not drained). Repeating the call is harmless.

## Errors

**Unknown secret, or the server was never verified or was removed**

```http
HTTP/1.1 401 Unauthorized
Content-Type: application/json

{"success":false,"error_code":"SERVER_SECRET_INVALID","error_message":"invalid server credential","data":null}
```

**Too many calls (shared limit, default 30 per minute per IP)**

```http
HTTP/1.1 429 Too Many Requests
Content-Type: application/json

{"success":false,"error_code":"RATE_LIMITED","error_message":"too many registration requests","data":null}
```

On `429`, `500` or a network error, retry with backoff.
