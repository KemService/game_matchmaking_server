# Custom Match

[← Game Client guide](../game-client.md)

A room where players choose teams and the host starts the match. Rooms can be public (listed) or private (invite code only).

```mermaid
stateDiagram-v2
    [*] --> waiting: create_custom_match
    waiting --> ready: start_custom_match
    ready --> waiting: decline, timeout, member leaves
    ready --> starting: everyone ready
    starting --> waiting: ALLOCATION_FAILED
    starting --> [*]: ALLOCATION_UNKNOWN
    starting --> in_match: match_found
    in_match --> waiting: match-end
```

```mermaid
sequenceDiagram
    participant H as Host
    participant M as Matchmaking
    participant G as Guest
    H->>M: create_custom_match
    M-->>H: custom_match_updated, custom_match_invite
    G->>M: join_custom_match
    M-->>H: custom_match_updated
    M-->>G: custom_match_updated
    H->>M: start_custom_match
    M-->>H: custom_match_updated state=ready
    M-->>G: custom_match_updated state=ready
    H->>M: custom_match_ready
    G->>M: custom_match_ready
    M-->>H: match_found
    M-->>G: match_found
```

## Commands by role

| Command | Host | Member | Allowed states |
|---|---|---|---|
| [`leave_custom_match`](protocol/commands/leave_custom_match.md) | Yes | Yes | `waiting`, `ready`, `in_match` |
| [`change_custom_match_team`](protocol/commands/change_custom_match_team.md) | Yes | Yes | `waiting` |
| [`custom_match_ready`](protocol/commands/custom_match_ready.md) | Yes | Yes | `ready` |
| [`custom_match_return`](protocol/commands/custom_match_return.md) | Yes | Yes | `waiting`, `in_match` |
| [`start_custom_match`](protocol/commands/start_custom_match.md) | Yes | No | `waiting` |
| [`kick_custom_match_member`](protocol/commands/kick_custom_match_member.md) | Yes | No | `waiting`, `ready` |
| [`add_custom_match_bot`](protocol/commands/add_custom_match_bot.md) | Yes | No | `waiting` |
| [`remove_custom_match_bot`](protocol/commands/remove_custom_match_bot.md) | Yes | No | `waiting` |
| [`rotate_custom_match_code`](protocol/commands/rotate_custom_match_code.md) | Yes | No | `waiting` |

Entry commands: [`list_custom_match_modes`](protocol/commands/list_custom_match_modes.md), [`create_custom_match`](protocol/commands/create_custom_match.md), [`join_custom_match`](protocol/commands/join_custom_match.md), [`list_custom_matches`](protocol/commands/list_custom_matches.md).

Events: [`custom_match_updated`](protocol/events/custom_match_updated.md), [`custom_match_invite`](protocol/events/custom_match_invite.md), [`custom_match_left`](protocol/events/custom_match_left.md), [`custom_match_start_failed`](protocol/events/custom_match_start_failed.md), [`match_found`](protocol/events/match_found.md).

## Ready check and start

`start_custom_match` always opens a ready check. All humans, host included, must accept. Expiry, a decline or a lost member returns the room to `waiting`.

In `starting`, the server checks every human's status and reads their data (with authentication enabled). If anyone fails (banned, signed out, User Service error), the others get `custom_match_start_failed`. A refused player is removed from the room and [disconnected](authentication.md#status-checks). `match_found` for a room carries `custom_match_id` instead of `ticket_id`.

## After the match

- The room stays `in_match` until the Game Logic Server calls [match-end](../game-logic-server/api/matchmaking/match-end.md). Every human is `away: true`.
- A member who returns early can `leave_custom_match`, or send `custom_match_return` and wait. Other commands return `CUSTOM_MATCH_IN_PROGRESS`.
- When the match ends the room is `waiting` again. Members still `away` at `return_by` are removed with `not_returned` and may rejoin. The host cannot start while anyone is `away`.

## Deadlines

A `waiting` room past `expires_at` is disbanded (`custom_match_left`, `expired`). The countdown starts at creation and restarts only after a match has ended. Ready checks and allocation do not count; joining, leaving or switching teams does not extend it. Deadlines are checked every 5 seconds. Defaults: `CUSTOM_MATCH_START_TIMEOUT_SEC=600`, `MATCH_RETURN_TIMEOUT_SEC=60`.
