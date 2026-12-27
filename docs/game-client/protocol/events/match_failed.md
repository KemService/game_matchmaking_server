# `match_failed` (`0x63`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

**Sent when:** A ticket that was already queued ended with an error.

**Sent to:** The owner of the ticket.

## Fields in `data`

| Field | Type | Description |
|---|---|---|
| `ticket_id` | string | The failed ticket |
| `error_code` | string | `QUEUE_TIMEOUT`, `NO_SERVER_AVAILABLE`, `GAME_DISABLED`, `INVALID_MODE` or `INTERNAL_ERROR` |
| `error_message` | string | Human-readable text |

## Example

Frame `0x63 00 00` followed by:

```json
{
  "data": {
    "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
    "error_code": "QUEUE_TIMEOUT",
    "error_message": "no match found within max_wait_sec"
  }
}
```

## What the client should do

Leave the searching screen, explain by `error_code`, and offer to search again. A single server rejecting the match does not send this event: the ticket stays queued while other servers are tried.
