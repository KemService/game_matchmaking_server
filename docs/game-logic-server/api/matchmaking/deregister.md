# Deregister

[← Game Logic Server guide](../../../game-logic-server.md) · [Error codes](../../../error-codes.md)

`POST /api/internal/servers/deregister`

| | |
|---|---|
| Direction | Game Logic Server → Matchmaking (Admin API, default port 8081) |
| Authentication | `Authorization: Bearer <server_secret>` |
| When | The server is being removed for good |
| Request body | None |

## Example

```sh
curl -i -X POST https://matchmaking-admin.example.com/api/internal/servers/deregister \
  -H "Authorization: Bearer Qw8eR2tY6uI0oP4aS9dF3gH7jK1lZ5xC8vB2nM6qW0e"
```

## Success

```http
HTTP/1.1 204 No Content
```

Deletes the registration. The `server_secret` stops working; to come back you must [register](register.md) again. For a temporary shutdown use [offline](offline.md).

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
