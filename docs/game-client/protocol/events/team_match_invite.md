# `team_match_invite` (`0x69`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

**Sent when:** You create a team or rotate its code.

**Sent to:** The leader.

## Fields in `data`

| Field | Type | Description |
|---|---|---|
| `invite_code` | string | [Team invite code](../../invite-codes.md) |

## Example

Frame `0x69 00 00` followed by:

```json
{
  "data": {
    "invite_code": "T003Q9XB"
  }
}
```

## What the client should do

Show or share the code. Discard any earlier one.
