# `custom_match_updated` (`0x70`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

**Sent when:** Anything about your room changes.

**Sent to:** Every human member.

## Fields in `data`

| Field | Type | Description |
|---|---|---|
| `game_id` | string | Game |
| `custom_match_id` | string | Room |
| `mode` | string | Mode |
| `region` | string | Region |
| `public` | boolean | Listed publicly |
| `host_id` | string | `member_id` of the host |
| `state` | string | `waiting`, `ready`, `starting` or `in_match` |
| `members` | array | `member_id`, `team`, `is_bot`, `ready`, `away` |
| `ready_id` | string | Current ready check or allocation attempt, or empty |
| `ready_deadline` | integer | Unix milliseconds, 0 if none |
| `expires_at` | integer | Room is disbanded if no match starts by then (Unix ms, 0 if none) |
| `return_by` | integer | `away` members are removed after this (Unix ms, 0 if none) |

## Example

Frame `0x70 00 00` followed by:

Waiting:

```json
{
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "mode": "duel",
    "region": "ap-southeast",
    "public": true,
    "host_id": "usr_1001",
    "state": "waiting",
    "members": [
      {
        "member_id": "usr_1001",
        "team": 1,
        "is_bot": false,
        "ready": false,
        "away": false
      },
      {
        "member_id": "usr_1002",
        "team": 2,
        "is_bot": false,
        "ready": false,
        "away": false
      }
    ],
    "ready_id": "",
    "ready_deadline": 0,
    "expires_at": 1797826200000,
    "return_by": 0
  }
}
```

Ready check:

```json
{
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "mode": "duel",
    "region": "ap-southeast",
    "public": true,
    "host_id": "usr_1001",
    "state": "ready",
    "members": [
      {
        "member_id": "usr_1001",
        "team": 1,
        "is_bot": false,
        "ready": true,
        "away": false
      },
      {
        "member_id": "usr_1002",
        "team": 2,
        "is_bot": false,
        "ready": false,
        "away": false
      }
    ],
    "ready_id": "m_01JFG8W7MNPQRSTVWXYZ012345",
    "ready_deadline": 1797825630000,
    "expires_at": 0,
    "return_by": 0
  }
}
```

In a match:

```json
{
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "mode": "duel",
    "region": "ap-southeast",
    "public": true,
    "host_id": "usr_1001",
    "state": "in_match",
    "members": [
      {
        "member_id": "usr_1001",
        "team": 1,
        "is_bot": false,
        "ready": false,
        "away": true
      },
      {
        "member_id": "usr_1002",
        "team": 2,
        "is_bot": false,
        "ready": false,
        "away": true
      }
    ],
    "ready_id": "",
    "ready_deadline": 0,
    "expires_at": 0,
    "return_by": 0
  }
}
```

## What the client should do

Replace your whole room view with this payload. Work out whether you are host by comparing `host_id` with your `user_id`; with auth disabled, your `member_id` is the one in the room you create or the new one that appears after you join.
