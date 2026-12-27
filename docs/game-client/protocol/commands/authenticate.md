# `authenticate` (`0x32`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Authenticate the connection. Every other command is rejected with `NOT_AUTHENTICATED` until this one succeeds.

**Who and when:** A new connection, once, within `WS_AUTH_TIMEOUT_SEC` (default 10) of connecting.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `access_token` | string | When auth is enabled | Access token from your account system. Ignored when auth is disabled |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x32 00 00` followed by:

```json
{ "request_id": 1, "data": { "access_token": "<access_token>" } }
```

With `AUTH_MODE=disabled`:

```json
{ "request_id": 1, "data": {} }
```

## Response

Success (`0x06`):

```json
{
  "request_id": 1,
  "action": "AUTHENTICATE",
  "success": true,
  "error_code": null,
  "error_message": null,
  "data": { "user_id": "0c4f2a9e-7b3d-4e51-9a86-2f1d5c7b8a30" }
}
```

With authentication disabled, `user_id` is anonymous and new for every connection.

## Errors

| `error_code` | Cause | Connection |
|---|---|---|
| `INVALID_TOKEN` | The token is wrong, expired or revoked | Closed with `1008` |
| `USER_BANNED` | The account is banned | Closed with `1008` |
| `ALREADY_AUTHENTICATED` | The connection is already authenticated | Stays open |
| `INVALID_REQUEST` | Missing `access_token` (auth enabled) | Stays open; try again before the deadline |
| `RATE_LIMITED` | Too many attempts from the IP address | Stays open |
| `INTERNAL_ERROR` | User Service or another internal failure | Stays open; try again before the deadline |

A ban that applies to a single game is not checked here. It is checked when a search or a match starts.
