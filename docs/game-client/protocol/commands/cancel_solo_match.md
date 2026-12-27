# `cancel_solo_match` (`0x41`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Leave the Solo Match queue.

**Who and when:** A connection with a queued ticket.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `ticket_id` | string | No | If present, it must be this connection's ticket |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x41 00 00` followed by:

```json
{
  "request_id": 1,
  "data": {
    "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW"
  }
}
```

## Response

Success (`0x06`):

```json
{
  "request_id": 1,
  "action": "CANCEL_SOLO_MATCH",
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
  "action": "CANCEL_SOLO_MATCH",
  "success": false,
  "error_code": "TICKET_NOT_FOUND",
  "error_message": "no active ticket to cancel",
  "data": null
}
```

## Events

**[`canceled`](../events/canceled.md)** to you. Arrives before the response.

```json
{
  "data": {
    "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
    "reason": "client_cancel"
  }
}
```

## Errors

| `error_code` | Cause |
|---|---|
| `TICKET_NOT_FOUND` | No queued ticket, a different `ticket_id`, or the match was already found |
| `TEAM_MATCH_BUSY` | You are in a team; use [`cancel_team_match`](cancel_team_match.md) |

`INVALID_REQUEST`, `RATE_LIMITED`, `INTERNAL_ERROR` and token errors are described in [general errors](../../../error-codes.md#websocket-general).

## Notes

This command takes no `token` and no `game_id`.
