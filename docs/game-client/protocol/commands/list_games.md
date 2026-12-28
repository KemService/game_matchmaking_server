# `list_games` (`0x33`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

List the games that are enabled.

**Who and when:** Any authenticated connection, also while queued, in a team or in a room.

## Fields in `data`

None. `data` must be `{}`; any field in it is rejected with `INVALID_REQUEST`.

## Request

Frame `0x33 00 00` followed by:

```json
{
  "request_id": 1,
  "data": {}
}
```

## Response

Success (`0x06`):

```json
{
  "request_id": 1,
  "action": "LIST_GAMES",
  "success": true,
  "error_code": null,
  "error_message": null,
  "data": {
    "items": [
      { "game_code": "chess", "name": "Chess" }
    ]
  }
}
```

Failure:

```json
{
  "request_id": 1,
  "action": "LIST_GAMES",
  "success": false,
  "error_code": "RATE_LIMITED",
  "error_message": "too many requests",
  "data": null
}
```

## Events

None.

## Errors

Only the [general errors](../../../error-codes.md#websocket-general): `INVALID_REQUEST`, `NOT_AUTHENTICATED`, `RATE_LIMITED` and `INTERNAL_ERROR`.

## Notes

Send `game_code` in the other commands, for example [`list_solo_match_modes`](list_solo_match_modes.md); `name` is only for showing to players. Items are sorted by `game_code`, without paging. `items` is empty when no game is enabled.
