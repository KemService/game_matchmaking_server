# Invite codes

[← Game Client guide](../game-client.md)

A code is 8 to 18 ASCII letters and digits. The first character tells you which command to use:

| Prefix | Meaning | Command | Example |
|---|---|---|---|
| `C` | Custom Match room | [`join_custom_match`](protocol/commands/join_custom_match.md) | `C00AK7M2` |
| `T` | Team | [`join_team_match`](protocol/commands/join_team_match.md) | `T003Q9XB` |

`C00AK7M2` is the prefix `C`, a counter `00A` and the random suffix `K7M2`; the counter grows when needed.

For a single "enter code" box: trim the input, check the characters, upper-case it, then choose the command by its first character.

```json
{"request_id":3,"data":{"game_code":"<game_code>","invite_code":"C00AK7M2"}}
```

The server accepts either case. Always send `game_code` with the invite code: codes are per game. A rotated code stops working at once, and old-format codes are no longer valid. Public rooms can also be joined by `custom_match_id`.
