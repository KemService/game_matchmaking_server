# Rooms and players

[← Game Logic Server guide](../game-logic-server.md)

## From Accept to play

1. [Accept](api/server/accept.md) gives you `match_id`, `mode` and the roster. Create the room and map each human `join_token` to its roster entry.
2. Matchmaking sends each of those players [`match_found`](../game-client/protocol/events/match_found.md) with your address and their token.
3. The client connects with your game protocol and sends the token. Look up the room and the player. With the Game Relay Server this is `AUTH_JOIN`.
4. When the match ends, call [match-end](api/matchmaking/match-end.md).

Clean up rooms that nobody joins.

## Human and bot slots

| Slot | Roster | Connects? |
|---|---|---|
| Human | `player_id`, `is_bot: false` | Yes, with its `join_token` |
| Bot added by Matchmaking | `bot_id`, `is_bot: true` | No. It exists only in the roster; run the bot inside your server. The Relay does not accept its token |
| Bot process written by you, acting as a client | Appears as a human | Yes |

`is_room_master: true` marks exactly one human. In a Custom Match it is the host at the time of allocation.

## Player data

Humans carry `user_data` (a JSON object); bots do not.

| Mode | Source |
|---|---|
| `AUTH_MODE=enabled` | Read from the User Service when the search (Solo, Team) or the match (Custom) started; `{}` if none yet |
| `AUTH_MODE=disabled` | Sent by the Game Client, unverified. Absent for Custom Match players who sent none |

To change it, send the complete new object with [match-end](api/matchmaking/match-end.md). Your server never calls the User Service and needs no key for it. Do not log `user_data`. A Game Client may also write it through your account system, so do not use it as the only source for rewards or currency.
