# Team Match

[← Game Client guide](../game-client.md)

Players gather in a team, confirm they are ready, and queue together. A Team Match mode links to a Solo Match mode, which provides the queue, match size and wait limit. Teams of different Team Match modes are never put in the same match.

```mermaid
stateDiagram-v2
    [*] --> waiting: create_team_match / join_team_match
    waiting --> ready: find_team_match
    ready --> waiting: decline, cancel, timeout, member leaves
    ready --> searching: everyone ready
    searching --> waiting: cancel, failure
    searching --> in_match: match_found
    in_match --> waiting: match-end
```

```mermaid
sequenceDiagram
    participant L as Leader
    participant M as Matchmaking
    participant F as Friend
    L->>M: create_team_match
    M-->>L: team_match_invite, team_match_updated
    L->>F: share the code (your own channel)
    F->>M: join_team_match
    M-->>L: team_match_updated
    M-->>F: team_match_updated
    L->>M: find_team_match
    M-->>L: team_match_updated state=ready
    M-->>F: team_match_updated state=ready
    L->>M: team_match_ready
    F->>M: team_match_ready
    M-->>L: queued, then match_found
    M-->>F: queued, then match_found
```

## Commands by role

| Command | Leader | Member |
|---|---|---|
| [`list_team_match_modes`](protocol/commands/list_team_match_modes.md) | Yes | Yes |
| [`create_team_match`](protocol/commands/create_team_match.md) | Becomes leader | – |
| [`join_team_match`](protocol/commands/join_team_match.md) | – | Yes |
| [`find_team_match`](protocol/commands/find_team_match.md) | Yes | No |
| [`team_match_ready`](protocol/commands/team_match_ready.md) | Yes | Yes |
| [`cancel_team_match`](protocol/commands/cancel_team_match.md) | Yes | Yes |
| [`rotate_team_match_code`](protocol/commands/rotate_team_match_code.md) | Yes | No |
| [`kick_team_match_member`](protocol/commands/kick_team_match_member.md) | Yes | No |
| [`team_match_return`](protocol/commands/team_match_return.md) | Yes | Yes |
| [`leave_team_match`](protocol/commands/leave_team_match.md) | Yes | Yes |

Events: [`team_match_updated`](protocol/events/team_match_updated.md), [`team_match_invite`](protocol/events/team_match_invite.md), [`team_match_left`](protocol/events/team_match_left.md), plus `queued`, `canceled`, `match_found` and `match_failed` per member.

## Ready check

The leader's `find_team_match` opens it; every member, leader included, answers with `team_match_ready`. The last acceptance starts the search. If starting fails, that member gets the error in the Response and everyone sees `start_error`. Declining, cancelling, timing out, leaving or kicking returns the team to `waiting`. The timeout is the mode's `ready_check_timeout_sec`.

## After the match

- When `match_found` arrives, the team is `in_match` and every member is `away: true`.
- A member who returns early can `leave_team_match` to play elsewhere, or send `team_match_return` and wait; there is no need to send it again. Until the match ends, `find_team_match` and `join_team_match` return `TEAM_MATCH_IN_PROGRESS`.
- The match ends when the Game Logic Server calls [match-end](../game-logic-server/api/matchmaking/match-end.md).
- Members who have not sent `team_match_return` by `return_by` are removed with `not_returned`.

## Deadlines

A team that has not searched by `expires_at` is disbanded (`team_match_left`, `expired`). The countdown starts at creation, pauses during ready checks and searches, and restarts only after a match has ended. Defaults: `TEAM_MATCH_SEARCH_TIMEOUT_SEC=600`, `MATCH_RETURN_TIMEOUT_SEC=60`. Keep the WebSocket open while playing, or you leave the team.
