# `team_match_updated` (`0x68`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

**Sent when:** Anything about your team changes, including right after you create or join it.

**Sent to:** Every member, each with their own `you_index`.

## Fields in `data`

| Field | Type | Description |
|---|---|---|
| `game_id` | string | Game |
| `mode` | string | Team Match mode |
| `region` | string | Region |
| `state` | string | `waiting`, `ready`, `searching` or `in_match` |
| `members` | array | `member_id`, `ready`, `away`; the order is join order |
| `you_index` | integer | Your position in `members`, from 0 |
| `leader_index` | integer | Always 0 |
| `searching` | boolean | A search is running |
| `in_match` | boolean | The team's match is running |
| `ready_id` | string | Current ready check, or empty |
| `ready_deadline` | integer | Unix milliseconds, 0 if none |
| `expires_at` | integer | Team is disbanded if it has not searched by then (Unix ms, 0 if none) |
| `return_by` | integer | `away` members are removed after this (Unix ms, 0 if none) |
| `invite_code` | string | Present only for the leader |
| `start_error` | string | Present when the last search failed to start |

## Example

Frame `0x68 00 00` followed by:

Waiting:

```json
{
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "mode": "squad",
    "region": "ap-southeast",
    "state": "waiting",
    "members": [
      {
        "member_id": "usr_1001",
        "ready": false,
        "away": false
      },
      {
        "member_id": "usr_1002",
        "ready": false,
        "away": false
      }
    ],
    "you_index": 0,
    "leader_index": 0,
    "searching": false,
    "in_match": false,
    "ready_id": "",
    "ready_deadline": 0,
    "expires_at": 1797826200000,
    "return_by": 0,
    "invite_code": "T003Q9XB"
  }
}
```

Ready check, as a member sees it:

```json
{
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "mode": "squad",
    "region": "ap-southeast",
    "state": "ready",
    "members": [
      {
        "member_id": "usr_1001",
        "ready": true,
        "away": false
      },
      {
        "member_id": "usr_1002",
        "ready": false,
        "away": false
      }
    ],
    "you_index": 1,
    "leader_index": 0,
    "searching": false,
    "in_match": false,
    "ready_id": "tkt_01JFG8W7MNPQRSTVWXYZ012345",
    "ready_deadline": 1797825630000,
    "expires_at": 0,
    "return_by": 0
  }
}
```

Search failed to start:

```json
{
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "mode": "squad",
    "region": "ap-southeast",
    "state": "waiting",
    "members": [
      {
        "member_id": "usr_1001",
        "ready": false,
        "away": false
      },
      {
        "member_id": "usr_1002",
        "ready": false,
        "away": false
      }
    ],
    "you_index": 0,
    "leader_index": 0,
    "searching": false,
    "in_match": false,
    "ready_id": "",
    "ready_deadline": 0,
    "expires_at": 1797826200000,
    "return_by": 0,
    "invite_code": "T003Q9XB",
    "start_error": "TEAM_MATCH_CONDITIONS_NOT_MET"
  }
}
```

## What the client should do

Replace your whole team view with this payload.
