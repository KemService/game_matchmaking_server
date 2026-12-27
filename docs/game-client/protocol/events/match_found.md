# `match_found` (`0x62`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

**Sent when:** A Game Logic Server accepted the match.

**Sent to:** Every human player in the match, each with their own `join_token`.

## Fields in `data`

| Field | Type | Description |
|---|---|---|
| `ticket_id` | string | Solo and Team Match only |
| `custom_match_id` | string | Custom Match only |
| `match_id` | string | The match |
| `game_id` | string | Game |
| `mode` | string | Mode of the match |
| `region` | string | Region |
| `server_id` | string | Game Logic Server that accepted the match |
| `server_host` | string | Address to connect to |
| `server_port` | integer | Port to connect to |
| `team` | integer | Your team, from 1 |
| `join_token` | string | Your secret entry token, 43 base64url characters. Do not log it |
| `expires_at` | integer or null | Unix seconds when `join_token` expires; `null` if the server set no lifetime |
| `players` | array | `user_id`, `team`, `is_bot` for every slot. Server-added bots appear as `bot_...` |

## Example

Frame `0x62 00 00` followed by:

Solo Match or Team Match:

```json
{
  "data": {
    "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
    "match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "mode": "duel",
    "region": "ap-southeast",
    "server_id": "srv_01jfg8x1a2b3c4d5e6f7g8h9jk",
    "server_host": "play.example.com",
    "server_port": 7777,
    "team": 1,
    "join_token": "<join_token>",
    "expires_at": 1797825660,
    "players": [
      {
        "user_id": "usr_1001",
        "team": 1,
        "is_bot": false
      },
      {
        "user_id": "usr_1002",
        "team": 2,
        "is_bot": false
      }
    ]
  }
}
```

Custom Match:

```json
{
  "data": {
    "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "mode": "duel",
    "region": "ap-southeast",
    "server_id": "srv_01jfg8x1a2b3c4d5e6f7g8h9jk",
    "server_host": "play.example.com",
    "server_port": 7777,
    "team": 1,
    "join_token": "<join_token>",
    "expires_at": 1797825660,
    "players": [
      {
        "user_id": "usr_1001",
        "team": 1,
        "is_bot": false
      },
      {
        "user_id": "usr_1002",
        "team": 2,
        "is_bot": false
      }
    ]
  }
}
```

## What the client should do

Connect to `server_host:server_port` with your game protocol and send `join_token`. See [joining a game](../../joining-a-game.md). Keep the WebSocket open if you want to stay in your team or room.
