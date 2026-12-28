# `custom_match_invite` (`0x71`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

**Sent when:** You create a room, rotate its code, or become host.

**Sent to:** The host.

## Fields in `data`

| Field | Type | Description |
|---|---|---|
| `custom_match_id` | string | Room |
| `invite_code` | string | [Room invite code](../../invite-codes.md) |

## Example

Frame `0x71 00 00` followed by:

```json
{
  "data": {
    "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "invite_code": "C00AK7M2"
  }
}
```

## What the client should do

Show or share the code. Discard any earlier one.
