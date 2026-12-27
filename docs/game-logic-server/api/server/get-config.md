# Read configuration

[← Game Logic Server guide](../../../game-logic-server.md) · [Error codes](../../../error-codes.md)

`GET <config_url>`

| | |
|---|---|
| Direction | Admin API → Game Logic Server |
| Authentication | `Authorization: Bearer <server_secret>` |
| URL | `config_url` |
| Timeout | `HEALTHCHECK_TIMEOUT_MS`, default 1500 ms |
| Redirects | Not followed |

## When

An operator opens the game configuration of an online server.

## Request

```http
GET /config HTTP/1.1
Host: game.example.com
Authorization: Bearer Qw8eR2tY6uI0oP4aS9dF3gH7jK1lZ5xC8vB2nM6qW0e
Accept: application/json
```

## Response

```http
HTTP/1.1 200 OK
Content-Type: application/json

{"success":true,"error_code":"","error_message":"","data":{"limit":8,"rules":{"mode":"a"}}}
```

`data` must be a JSON object. A bare object without the envelope is rejected.

## Rules

Return only fields that an operator may edit. Never include credentials, secrets or internal data. The Admin API also rejects any key, at any depth, that ends in `secret`, `password`, `token`, `registrationkey`, `privatekey`, `apikey`, `cookie` or `authorization` (ignoring case, `_`, `-` and spaces). Limit: 1 MiB and 64 levels.

## Errors you return

**Wrong or missing secret**

```http
HTTP/1.1 401 Unauthorized
Content-Type: application/json

{"success":false,"error_code":"UNAUTHORIZED","error_message":"invalid credential","data":null}
```

The operator sees `CONFIG_FAILED` (502) for an invalid response or connection failure and `CONFIG_TIMEOUT` (504) on timeout.
