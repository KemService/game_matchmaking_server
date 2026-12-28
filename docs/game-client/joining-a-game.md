# Joining a game

[← Game Client guide](../game-client.md)

[`match_found`](protocol/events/match_found.md) gives you everything you need:

```json
{"data":{"match_id":"m_01JFG8W0ABCDEF0123456789AB","server_host":"play.example.com","server_port":7777,"join_token":"<join_token>","expires_at":1797825660,"team":1}}
```

(Only the fields used for joining are shown.)

1. Connect to `server_host:server_port` using your game's protocol.
2. Send `join_token`. The Game Logic Server uses it to find your room. With the Game Relay Server this is `AUTH_JOIN`.
3. Join before `expires_at` (Unix seconds) when it is not `null`.

What happens between your client and your Game Logic Server is defined by your game. The server side is described in [rooms and players](../game-logic-server/rooms-and-players.md).

Matchmaking keeps the WebSocket open after `match_found`. Keep it open to stay in your team or room and send `team_match_return` or `custom_match_return` afterwards. A Solo Match client may close it.

## Running a bot as a client

A bot process you write can use this same flow: connect, send `find_solo_match`, receive its own `join_token`. Matchmaking counts it as a human player (`is_bot: false`). With authentication enabled it needs a valid access token. Bots that Matchmaking adds itself appear only in the roster and never connect this way.
