# `queued` (`0x60`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

**Sent when:** A ticket entered the queue, after `find_solo_match` or a completed team ready check.

**Sent to:** The player who owns the ticket.

## Fields in `data`

| Field | Type | Description |
|---|---|---|
| `ticket_id` | string | Your ticket |
| `game_id` | string | Game |
| `mode` | string | Queue mode. For a team, the linked Solo Match mode |
| `region` | string | Queue region |
| `max_wait_sec` | integer | Wait limit in seconds when queued; 0 means no limit. An operator can change it for waiting tickets |
| `queued_at` | integer | Unix seconds |

## Example

Frame `0x60 00 00` followed by:

```json
{
  "data": {
    "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "mode": "duel",
    "region": "ap-southeast",
    "max_wait_sec": 60,
    "queued_at": 1797825600
  }
}
```

## What the client should do

Show the searching screen and keep the connection open. End the search only when the server sends `match_found`, `match_failed` or `canceled`.
