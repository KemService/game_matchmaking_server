# `team_match_left` (`0x6A`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

**Sent when:** You are no longer in the team.

**Sent to:** The removed player, if still connected.

## Fields in `data`

| Field | Type | Description |
|---|---|---|
| `reason` | string (optional) | `kicked`, `expired` or `not_returned`. Absent when you left with `leave_team_match` |

## Example

Frame `0x6A 00 00` followed by:

Removed by the server or the leader:

```json
{
  "data": {
    "reason": "kicked"
  }
}
```

Left on purpose:

```json
{
  "data": {}
}
```

## What the client should do

Close the team screen.
