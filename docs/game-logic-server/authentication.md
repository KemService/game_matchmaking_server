# Authentication

[← Game Logic Server guide](../game-logic-server.md)

All calls use `Authorization: Bearer <value>` over HTTPS.

| Call | Value |
|---|---|
| You → [register](api/matchmaking/register.md) | Registration Key (`mm_reg_...`) |
| Matchmaking → [verify](api/server/verify.md) | Your `verification_code` |
| Every other call, both directions | `server_secret` |

```mermaid
sequenceDiagram
    participant S as Game Logic Server
    participant M as Matchmaking
    Note over S: create and store verification_code
    S->>M: register (Bearer Registration Key, verification_code)
    M-->>S: 201
    M->>S: verify (Bearer verification_code, server_secret)
    Note over S: store server_secret
    S-->>M: 204
    M->>S: accept, health, ... (Bearer server_secret)
    S->>M: online, match-end, ... (Bearer server_secret)
```

## Checking incoming requests

Compare in constant time and answer `401` when the value is missing or wrong:

```go
func authorized(r *http.Request, secret string) bool {
    got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
    return ok && subtle.ConstantTimeCompare([]byte(got), []byte(secret)) == 1
}
```

```http
HTTP/1.1 401 Unauthorized
Content-Type: application/json

{"success":false,"error_code":"UNAUTHORIZED","error_message":"invalid credential","data":null}
```

Matchmaking does not follow redirects on any of these calls. If you lose the `server_secret`, ask the operator to delete the server and register again.
