# `custom_match_left` (`0x72`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

**Sent when:** You are no longer in the room.

**Sent to:** The removed player, if still connected.

## Fields in `data`

| Field | Type | Description |
|---|---|---|
| `custom_match_id` | string | Room |
| `reason` | string | `left`, `kicked`, `expired`, `not_returned` or `disconnected` |

## Example

Frame `0x72 00 00` followed by:

```json
{
  "data": {
    "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "reason": "kicked"
  }
}
```

## What the client should do

Close the room screen. After `expired` or `not_returned` you may create or join a room again.
