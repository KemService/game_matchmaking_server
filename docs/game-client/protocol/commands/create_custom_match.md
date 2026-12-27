# `create_custom_match` (`0x50`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Create a room and become its host.

**Who and when:** A connection that is not queued, in a team or in another room.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_id` | string | Yes | Game ID from the Admin page, at most 128 characters |
| `mode` | string | Yes | `mode_id` of an enabled Custom Match mode |
| `public` | boolean | No | Default `false`. Public rooms appear in [`list_custom_matches`](list_custom_matches.md) |
| `region` | string | No | Default `DEFAULT_REGION` |
| `token` | string | When auth is enabled and the connection is not authenticated | Access token; a new one [refreshes](../../authentication.md#refreshing-the-token) |
| `user_data` | object | No | Auth disabled only. Passed to your Game Logic Server, never to other players |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x50 00 00` followed by:

```json
{
  "request_id": 1,
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "mode": "duel",
    "public": true,
    "region": "ap-southeast",
    "token": "<access_token>"
  }
}
```

## Response

Success (`0x06`):

```json
{
  "request_id": 1,
  "action": "CREATE_CUSTOM_MATCH",
  "success": true,
  "error_code": null,
  "error_message": null,
  "data": null
}
```

Failure:

```json
{
  "request_id": 1,
  "action": "CREATE_CUSTOM_MATCH",
  "success": false,
  "error_code": "CUSTOM_MATCH_DISABLED",
  "error_message": "custom match disabled",
  "data": null
}
```

## Events

**[`custom_match_updated`](../events/custom_match_updated.md)** to you. Holds the `custom_match_id` you use from now on.

```json
{
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "mode": "duel",
    "region": "ap-southeast",
    "public": true,
    "host_id": "usr_1001",
    "state": "waiting",
    "members": [
      {
        "member_id": "usr_1001",
        "team": 1,
        "is_bot": false,
        "ready": false,
        "away": false
      }
    ],
    "ready_id": "",
    "ready_deadline": 0,
    "expires_at": 1797826200000,
    "return_by": 0
  }
}
```

**[`custom_match_invite`](../events/custom_match_invite.md)** to you.

```json
{
  "data": {
    "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "invite_code": "C00AK7M2"
  }
}
```

## Errors

| `error_code` | Cause |
|---|---|
| `CUSTOM_MATCH_DISABLED` | Game disabled or no Custom Match mode |
| `GAME_NOT_FOUND` | Unknown `game_id` |
| `INVALID_MODE` | Unknown or disabled mode |
| `ALREADY_WAITING` | Already in a room or queued |
| `TEAM_MATCH_BUSY` | You are in a team |
| `INVALID_TOKEN` | Auth enabled and no token available |

`INVALID_REQUEST`, `RATE_LIMITED`, `INTERNAL_ERROR` and token errors are described in [general errors](../../../error-codes.md#websocket-general).
