# `canceled` (`0x61`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

**Sent when:** A queued ticket was cancelled without a result.

**Sent to:** The owner of the ticket.

## Fields in `data`

| Field | Type | Description |
|---|---|---|
| `ticket_id` | string | The cancelled ticket |
| `reason` | string | `client_cancel` (your `cancel_solo_match`) or `team_match_canceled` |

## Example

Frame `0x61 00 00` followed by:

```json
{
  "data": {
    "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
    "reason": "client_cancel"
  }
}
```

## What the client should do

Leave the searching screen.
