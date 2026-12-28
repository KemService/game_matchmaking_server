# Verify

[← Game Logic Server guide](../../../game-logic-server.md) · [Error codes](../../../error-codes.md)

`POST /api/internal/matchmaking/verify`

| | |
|---|---|
| Direction | Matchmaking → Game Logic Server |
| Authentication | `Authorization: Bearer <verification_code>` |
| URL | Fixed path on the same scheme, host and port as your `health_url` |
| Timeout | `HEALTHCHECK_TIMEOUT_MS`, default 1500 ms |
| Redirects | Not followed |

## When

After [register](../matchmaking/register.md), when an operator approves the server or the key auto-approves it. This call hands you the `server_secret` used by every later request.

## Request

```http
POST /api/internal/matchmaking/verify HTTP/1.1
Host: game.example.com
Authorization: Bearer Zk3pQ9xV1mN7rT4wY8bC2dF6gH0jK5lA9sD3fG7hJ1k
Content-Type: application/json

{"server_secret":"Qw8eR2tY6uI0oP4aS9dF3gH7jK1lZ5xC8vB2nM6qW0e"}
```

## What to do

1. Compare the Bearer value with the `verification_code` you stored (constant-time comparison).
2. Store `server_secret` durably.
3. Answer `204`.

The same code and secret sent again must return `204`. Reject a wrong code, and reject an attempt to replace a secret you already stored.

## Response

```http
HTTP/1.1 204 No Content
```

Only `204` counts as success. The server then becomes approved and online.

## Errors you return

**Wrong or missing secret**

```http
HTTP/1.1 401 Unauthorized
Content-Type: application/json

{"success":false,"error_code":"UNAUTHORIZED","error_message":"invalid credential","data":null}
```

If the call fails, the server stays "pending verification" and the operator can retry from the Admin page. A connection failure also marks it `unresponsive`.
