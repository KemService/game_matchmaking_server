# Authentication

[← Game Client guide](../game-client.md)

## Without authentication (`AUTH_MODE=disabled`)

No token is needed. The server assigns an anonymous `user_id` per connection. `find_solo_match` requires `user_data`; team and room commands accept it optionally. This data is not verified.

## With authentication (`AUTH_MODE=enabled`)

Get an access token from your account system, then send it in the `token` field of your first command:

```json
{"request_id":1,"data":{"game_id":"<game_id>","mode":"duel","token":"<access_token>"}}
```

The connection is now authenticated as that player; later commands may omit `token`. `user_data` sent by the client is ignored.

The first command must be one that can authenticate:

| Command | Without a token on an unauthenticated connection |
|---|---|
| `find_solo_match` | `INVALID_REQUEST` |
| `create_team_match`, `join_team_match` | `INVALID_TOKEN` |
| `list_custom_matches`, `create_custom_match`, `join_custom_match` | `INVALID_TOKEN` |

If the User Service rejects the token on an unauthenticated connection, you get `INVALID_TOKEN` or `USER_BANNED` and the connection closes with `1008`.

## Refreshing the token

Refresh with your account system, then put the new access token in `token` of any command except `cancel_solo_match`. The server never refreshes tokens and never accepts refresh tokens.

```json
{"request_id":9,"data":{"game_id":"<game_id>","custom_match_id":"<id>","ready_id":"<ready_id>","ready":true,"token":"<new_access_token>"}}
```

- The new token is verified and replaces the old one before the command runs.
- It must belong to the same player. Otherwise, or if it is invalid or expired, you get `INVALID_TOKEN`; the command does not run and the connection keeps the old token.
- A banned player gets `USER_BANNED` and is disconnected.
- Each new token counts against the per-player rate limit.

The server uses the latest token when it reads player data for a match, so refresh **before** the token can expire during a ready check or search, for example when less than 5 minutes remain and before starting or accepting.

| You are in | How to deliver a new token |
|---|---|
| A Custom Match room | With any room command that changes the room, such as `custom_match_ready`. If you refresh after accepting, send `custom_match_ready` again with the new token |
| A team | With `team_match_ready`; outside a ready check, with `team_match_return` while the team is not searching |
