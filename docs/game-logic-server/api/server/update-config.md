# Update configuration

[← Game Logic Server guide](../../../game-logic-server.md) · [Error codes](../../../error-codes.md)

`PATCH <config_url>`

| | |
|---|---|
| Direction | Admin API → Game Logic Server |
| Authentication | `Authorization: Bearer <server_secret>` |
| URL | `config_url` |
| Timeout | `HEALTHCHECK_TIMEOUT_MS`, default 1500 ms |
| Redirects | Not followed |

## When

An operator saves changes.

## Request

Only the changed top-level keys are sent.

```http
PATCH /config HTTP/1.1
Host: game.example.com
Authorization: Bearer Qw8eR2tY6uI0oP4aS9dF3gH7jK1lZ5xC8vB2nM6qW0e
Content-Type: application/json
Accept: application/json

{"limit":10}
```

## What to do

1. Validate the whole change before saving anything.
2. Replace each top-level key sent; keep keys that are absent.
3. Return the **complete** editable configuration in `data.config`, including unchanged and normalised values.

Your game decides when each change takes effect.

## Response

```http
HTTP/1.1 200 OK
Content-Type: application/json

{"success":true,"error_code":"","error_message":"","data":{"config":{"limit":10,"rules":{"mode":"a"}}}}
```

A missing or non-object `data.config` gives the operator a 502.

## Rules

Return only fields that an operator may edit. Never include credentials, secrets or internal data. The Admin API also rejects any key, at any depth, that ends in `secret`, `password`, `token`, `registrationkey`, `privatekey`, `apikey`, `cookie` or `authorization` (ignoring case, `_`, `-` and spaces). Limit: 1 MiB and 64 levels.

## Errors you return

**Rejected value**

```http
HTTP/1.1 400 Bad Request
Content-Type: application/json

{"success":false,"error_code":"INVALID_REQUEST","error_message":"limit must be between 1 and 64","data":null}
```

**Wrong or missing secret**

```http
HTTP/1.1 401 Unauthorized
Content-Type: application/json

{"success":false,"error_code":"UNAUTHORIZED","error_message":"invalid credential","data":null}
```

`400`, `409` and `422` reach the operator as `CONFIG_REJECTED` with the same status. A timeout after saving is possible: the operator should read the configuration again before resending.
