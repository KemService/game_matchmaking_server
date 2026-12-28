# Admin page guide

Use the Admin page to manage games, game servers and access. With Docker Compose on a development machine, open `http://127.0.0.1:8081`. In production, put a TLS reverse proxy or a VPN in front of it.

## Contents

- [Accounts and permissions](admin/accounts.md)
- [Games, modes and algorithms](admin/games-and-modes.md)
- [Game servers and Registration Keys](admin/servers-and-keys.md)
- [Overview, Ping and audit](admin/monitoring.md)

## API response format

Every Admin API JSON response has `success`, `error_code`, `error_message` and `data`. A 204 response has no body.

```json
{"success":true,"error_code":"","error_message":"","data":{}}
```

On failure `data` is null. `details` is present only when more information is needed, such as the invalid field.

```json
{"success":false,"error_code":"VALIDATION_ERROR","error_message":"<message>","data":null,"details":{"field":"email"}}
```
