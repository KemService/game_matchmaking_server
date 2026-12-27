# Authentication

[← Game Client guide](../game-client.md)

Every connection starts by sending [`authenticate`](protocol/commands/authenticate.md) (opcode `0x32`), **once**. No other command is accepted before it succeeds. A connection that has not authenticated within `WS_AUTH_TIMEOUT_SEC` (default 10) is closed with `1008`; `PING` does not extend this.

## Without authentication (`AUTH_MODE=disabled`)

Send `authenticate` with empty `data`. The server accepts immediately and assigns an anonymous `user_id` per connection.

```json
{"request_id":1,"data":{}}
```

`find_solo_match` requires `user_data`; team and room commands accept it optionally. This data is not verified.

## With authentication (`AUTH_MODE=enabled`)

Get an access token from your account system, then send it:

```json
{"request_id":1,"data":{"access_token":"<access_token>"}}
```

The token is used for this one check and is not stored. No other command takes a token, and there is nothing to refresh: the connection stays authenticated while your sign-in session is valid. `user_data` sent by the client is ignored.

## Status checks

The server asks the account system whether you may still play, and reads your data for the game, when:

- you send `find_solo_match`;
- a Team Match search starts, for every member;
- a Custom Match starts, for every player.

Creating, joining and leaving teams or rooms does not check.

| Result | What happens to the player concerned |
|---|---|
| Signed out or session expired (`INVALID_TOKEN`), banned (`USER_BANNED`), account deleted (`ACCOUNT_ARCHIVED`) | Disconnected with `1008`. Sign in again and reconnect |
| The game is switched off (`GAME_DISABLED`) | The search or start fails; the connection stays open |
| The account system cannot be reached | `INTERNAL_ERROR` or a failed start; the connection stays open |

In a Custom Match, a refused player receives `custom_match_left` with `reason` `invalid_token`, `user_banned` or `account_archived` before the connection closes. The others receive `custom_match_start_failed`. In a team, the others receive the failure and the refused player leaves the team.
