# Register

[← Game Logic Server guide](../../../game-logic-server.md) · [Error codes](../../../error-codes.md)

`POST /api/internal/servers/register`

| | |
|---|---|
| Direction | Game Logic Server → Matchmaking (Admin API, default port 8081) |
| Authentication | `Authorization: Bearer <Registration Key>` |
| When | Once, before the server can receive matches |

## Before you call

Generate 32 random bytes, encode them as base64url **without padding** (43 characters) and **store the value durably**. It is your `verification_code`: Matchmaking presents it back in the [verify call](../server/verify.md). The Registration Key determines the game.

## Request body

| Field | Type | Required | Rules |
|---|---|---|---|
| `verification_code` | string | Yes | 43 base64url characters |
| `health_url` | string | Yes | [health](../server/health.md) |
| `accept_url` | string | Yes | [accept](../server/accept.md) |
| `config_url` | string | Yes | [get](../server/get-config.md) and [update](../server/update-config.md) config |
| `drain_url` | string | Yes | [drain](../server/drain.md); must differ from `resume_url` |
| `resume_url` | string | Yes | [resume](../server/resume.md) |
| `start_url` | string | No | [start](../server/start.md) |
| `stop_url` | string | No | [stop](../server/stop.md) |
| `reset_url` | string | No | [reset](../server/reset.md) |
| `region` | string | No | Default `DEFAULT_REGION`. Must equal the key's region if the key is limited to one |
| `metadata` | object | No | Any JSON object, shown on the Admin page |

All URLs must be full `https://` URLs without user info, query or fragment. `health_url` and `accept_url` must be unique across servers. If the operator set `REGISTRATION_ALLOWED_CONTROL_CIDRS`, every host must resolve inside it. The body is at most 1 MiB.

## Example

```sh
curl -i -X POST https://matchmaking-admin.example.com/api/internal/servers/register \
  -H "Authorization: Bearer mm_reg_M4n8bV2cX6zL0kJ4hG8fD2sA6pO0iU4yT8rE2wQ6mN1" \
  -H "Content-Type: application/json" \
  -d '{
    "verification_code": "Zk3pQ9xV1mN7rT4wY8bC2dF6gH0jK5lA9sD3fG7hJ1k",
    "region": "ap-southeast",
    "health_url": "https://game.example.com/health",
    "accept_url": "https://game.example.com/accept",
    "config_url": "https://game.example.com/config",
    "drain_url": "https://game.example.com/drain",
    "resume_url": "https://game.example.com/resume",
    "metadata": {"version": "1.4.0"}
  }'
```

## Success

```http
HTTP/1.1 201 Created
```

There is no body. The server is now waiting for approval. A Registration Key with auto-approve triggers the [verify call](../server/verify.md) right away; otherwise an operator approves it on the Admin page. The server becomes online when verification succeeds.

## Errors

**Invalid field**

```http
HTTP/1.1 400 Bad Request
Content-Type: application/json

{"success":false,"error_code":"INVALID_PAYLOAD","error_message":"health_url is required","data":null,"details":{"field":"health_url"}}
```

**Unknown key**

```http
HTTP/1.1 401 Unauthorized
Content-Type: application/json

{"success":false,"error_code":"REGISTRATION_KEY_INVALID","error_message":"registration key is invalid","data":null}
```

**Key limited to another region**

```http
HTTP/1.1 403 Forbidden
Content-Type: application/json

{"success":false,"error_code":"REGISTRATION_KEY_SCOPE_MISMATCH","error_message":"registration key is not valid for this game or region","data":null}
```

**URL already in use**

```http
HTTP/1.1 409 Conflict
Content-Type: application/json

{"success":false,"error_code":"CONFLICT","error_message":"health_url is already used by another server","data":null,"details":{"field":"health_url"}}
```

**Too many calls**

```http
HTTP/1.1 429 Too Many Requests
Content-Type: application/json

{"success":false,"error_code":"RATE_LIMITED","error_message":"too many registration requests","data":null}
```

Also possible: `REGISTRATION_KEY_MISSING`, `REGISTRATION_KEY_REVOKED`, `GAME_NOT_FOUND`, `INTERNAL_ERROR`.
