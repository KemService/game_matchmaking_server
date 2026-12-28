# Testing your integration

[← Game Logic Server guide](../game-logic-server.md)

1. **Register.** Follow [register](api/matchmaking/register.md). Confirm your verify endpoint answered `204` and the Admin page shows the server approved, online and accepting matches.
2. **Health.** Press Ping on the Admin page and check the counts.
3. **Queue.** Open enough clients for your mode and send [`find_solo_match`](../game-client/protocol/commands/find_solo_match.md). Each should receive [`queued`](../game-client/protocol/events/queued.md).
4. **Accept.** Confirm your server receives the Accept request, creates the room for `match_id` and returns the address.
5. **Join.** Connect each client using the address and token from [`match_found`](../game-client/protocol/events/match_found.md). Confirm they land in the same room. Compare by `match_id`; do not log tokens.
6. **End.** Call [match-end](api/matchmaking/match-end.md) and expect `204`.
7. **Failures.** Answer Accept with `SERVER_FULL` and confirm no penalty. Drain and resume from the Admin page. Restart your server and call [online](api/matchmaking/online.md).

## Troubleshooting

| Symptom | Likely cause |
|---|---|
| Client gets `NO_SERVER_AVAILABLE` | No eligible server for that game and region; check the [states](server-lifecycle.md) |
| Server marked `unresponsive` after one Accept | Wrong status for the error code, missing envelope field, or slower than the timeout |
| Stuck in "pending verification" | Verify did not return exactly `204`, or the URL is not reachable over HTTPS |
| Rooms stay `in_match` | `match-end` not called or not retried |
| `401 SERVER_SECRET_INVALID` | Secret lost or server deleted; register again |
