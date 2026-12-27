# `create_team_match` (`0x42`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Create a team and become its leader.

**Who and when:** A connection that is not queued, in a team or in a room.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_id` | string | Yes | Game ID from the Admin page, at most 128 characters |
| `mode` | string | Yes | `mode_id` of an enabled Team Match mode |
| `region` | string | No | Default `DEFAULT_REGION` |
| `token` | string | When auth is enabled and the connection is not authenticated | Access token |
| `user_data` | object | No | Auth disabled only, for example `{"mmr":1200}` |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x42 00 00` followed by:

```json
{
  "request_id": 1,
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "mode": "squad",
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
  "action": "CREATE_TEAM_MATCH",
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
  "action": "CREATE_TEAM_MATCH",
  "success": false,
  "error_code": "ALREADY_WAITING",
  "error_message": "Team Match request rejected",
  "data": null
}
```

## Events

**[`team_match_invite`](../events/team_match_invite.md)** to you.

```json
{
  "data": {
    "invite_code": "T003Q9XB"
  }
}
```

**[`team_match_updated`](../events/team_match_updated.md)** to you. May arrive before or after the response.

```json
{
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "mode": "squad",
    "region": "ap-southeast",
    "state": "waiting",
    "members": [
      {
        "member_id": "usr_1001",
        "ready": false,
        "away": false
      }
    ],
    "you_index": 0,
    "leader_index": 0,
    "searching": false,
    "in_match": false,
    "ready_id": "",
    "ready_deadline": 0,
    "expires_at": 1797826200000,
    "return_by": 0,
    "invite_code": "T003Q9XB"
  }
}
```

## Errors

| `error_code` | Cause |
|---|---|
| `ALREADY_WAITING` | Already in a team, a room or a queue |
| `GAME_DISABLED` | Game unknown or disabled |
| `INVALID_MODE` | Unknown or disabled Team Match mode, or its Solo Match mode is disabled |
| `INVALID_TOKEN` | Auth enabled and no token available |

`INVALID_REQUEST`, `RATE_LIMITED`, `INTERNAL_ERROR` and token errors are described in [general errors](../../../error-codes.md#websocket-general).
