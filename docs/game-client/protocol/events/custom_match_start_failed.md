# `custom_match_start_failed` (`0x73`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

**Sent when:** No server could be allocated after the ready check.

**Sent to:** Every human member.

## Fields in `data`

| Field | Type | Description |
|---|---|---|
| `custom_match_id` | string | Room |
| `error_code` | string | `CUSTOM_MATCH_ALLOCATION_FAILED` or `CUSTOM_MATCH_ALLOCATION_UNKNOWN` |
| `error_message` | string | `custom match could not be started` |

## Example

Frame `0x73 00 00` followed by:

```json
{
  "data": {
    "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "error_code": "CUSTOM_MATCH_ALLOCATION_FAILED",
    "error_message": "custom match could not be started"
  }
}
```

## What the client should do

After `..._FAILED` stay in the room; the host can start again. After `..._UNKNOWN` the room is gone: close the screen.
