# Solo Match

[← Game Client guide](../game-client.md)

One player queues alone; Matchmaking builds the lobby from other players of the same game, mode and region.

```mermaid
stateDiagram-v2
    [*] --> Idle
    Idle --> Queued: find_solo_match / queued
    Queued --> Idle: cancel_solo_match / canceled
    Queued --> Idle: match_failed
    Queued --> Matched: match_found
    Matched --> [*]: join the Game Logic Server
```

```mermaid
sequenceDiagram
    participant C as Game Client
    participant M as Matchmaking
    C->>M: FIND_SOLO_MATCH (request_id 1)
    M-->>C: queued
    M-->>C: Response 1 success
    Note over M: waits for enough players, allocates a server
    M-->>C: match_found
```

| Step | Page |
|---|---|
| Choose a mode | [`list_solo_match_modes`](protocol/commands/list_solo_match_modes.md) |
| Start searching | [`find_solo_match`](protocol/commands/find_solo_match.md) |
| Ticket queued | [`queued`](protocol/events/queued.md) |
| Stop searching | [`cancel_solo_match`](protocol/commands/cancel_solo_match.md), [`canceled`](protocol/events/canceled.md) |
| Success | [`match_found`](protocol/events/match_found.md), then [join the game](joining-a-game.md) |
| Failure | [`match_failed`](protocol/events/match_failed.md) |

## Behaviour to plan for

- One ticket per connection, and one per player per game across connections.
- `max_wait_sec` in `queued` is for your progress display. The server decides when the search ends.
- A cancel can lose the race against a match: you then get `TICKET_NOT_FOUND` and `match_found`.
- If a Game Logic Server rejects the lobby, the ticket stays queued while other servers are tried. `match_failed` with `NO_SERVER_AVAILABLE` comes only after the grace period.
- Disconnecting cancels the ticket.

## Player data and MMR

The `mmr` algorithm reads `mmr` from `user_data`; a missing or non-numeric value counts as 0. With authentication enabled it comes from the User Service, otherwise from the client. The accepted MMR range widens the longer a player waits, according to the mode's settings.
