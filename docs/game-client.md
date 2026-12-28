# Game Client guide

[← Integration guide](integration-guide.md)

A Game Client talks to Matchmaking over a WebSocket ([`mm.v1`](game-client/protocol/README.md)) to get a match, then talks to your Game Logic Server with your own game protocol.

## Quick start

With `AUTH_MODE=disabled` and a `duel` mode, run two clients:

1. Connect to `ws://127.0.0.1:8080/ws/matchmaking` with subprotocol `mm.v1`.
2. Send [`authenticate`](game-client/protocol/commands/authenticate.md) (opcode `0x32`) with `{"request_id":1,"data":{}}`.
3. Send [`find_solo_match`](game-client/protocol/commands/find_solo_match.md) (opcode `0x40`):

   ```json
   {"request_id":2,"data":{"game_code":"<game_code>","mode":"duel","user_data":{"mmr":1200}}}
   ```

4. Receive [`queued`](game-client/protocol/events/queued.md) and the Response:

   ```json
   {"data":{"ticket_id":"tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW","game_code":"<game_code>","mode":"duel","region":"ap-southeast","max_wait_sec":60,"queued_at":1797825600}}
   ```

5. When both clients are queued, receive [`match_found`](game-client/protocol/events/match_found.md).
6. [Join the game](game-client/joining-a-game.md) with `server_host`, `server_port` and `join_token`.

A code sample for building frames is in the [protocol page](game-client/protocol/README.md#frame). A registered Game Logic Server is required, otherwise the search ends with `NO_SERVER_AVAILABLE`.

## Choosing a flow

| Flow | Use when | Guide |
|---|---|---|
| Solo Match | One player, automatic opponents | [Solo Match](game-client/solo-match.md) |
| Team Match | Friends queue together against others | [Team Match](game-client/team-match.md) |
| Custom Match | A room where the host controls teams and start | [Custom Match](game-client/custom-match.md) |

A connection is in at most one of these at a time, and a player has at most one search or room per game.

## Guides

- [Connection](game-client/connection.md): URL, limits, disconnects, reconnecting
- [Authentication](game-client/authentication.md): `authenticate` and status checks
- [Invite codes](game-client/invite-codes.md)
- [Joining a game](game-client/joining-a-game.md)

## Reference

- [`mm.v1` protocol](game-client/protocol/README.md), with one page per [command](game-client/protocol/README.md#commands) and [event](game-client/protocol/README.md#events)
- [Error codes](error-codes.md)

## Checklist

- [ ] Handle events that arrive before or after the Response.
- [ ] Replace team and room views with each full update; do not patch.
- [ ] Handle `match_failed`, `canceled` and every `*_left` event.
- [ ] Reconnect with backoff after close code `1001`; queue or room membership is not restored.
- [ ] Send `authenticate` first, and reconnect with a fresh access token after `1008`.
- [ ] Never log access tokens or `join_token`.
