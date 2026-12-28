# `list_team_match_modes` (`0x4C`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

List the Team Match modes that can be used: the mode and its linked Solo Match mode are both enabled.

**Who and when:** Any authenticated connection, also while queued, in a team or in a room.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_code` | string | Yes | Game code from the Admin page, lower case (case-sensitive), at most 255 characters |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x4C 00 00` followed by:

```json
{
  "request_id": 1,
  "data": {
    "game_code": "chess"
  }
}
```

## Response

Success (`0x06`):

```json
{
  "request_id": 1,
  "action": "LIST_TEAM_MATCH_MODES",
  "success": true,
  "error_code": null,
  "error_message": null,
  "data": {
    "game_code": "chess",
    "items": [
      { "mode_id": "party", "display_name": "Party" }
    ]
  }
}
```

Failure:

```json
{
  "request_id": 1,
  "action": "LIST_TEAM_MATCH_MODES",
  "success": false,
  "error_code": "GAME_DISABLED",
  "error_message": "game is disabled",
  "data": null
}
```

## Events

None.

## Errors

| `error_code` | Cause |
|---|---|
| `GAME_NOT_FOUND` | Unknown `game_code` |
| `GAME_DISABLED` | The game is disabled |

`INVALID_REQUEST`, `NOT_AUTHENTICATED`, `RATE_LIMITED` and `INTERNAL_ERROR` are described in [general errors](../../../error-codes.md#websocket-general).

## Notes

Send `mode_id` as `mode` in [`create_team_match`](create_team_match.md); `display_name` is only for showing to players. Items keep the order of the game's configuration. `items` is empty when the game has no available mode.
