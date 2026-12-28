# `mm.v1` protocol

[← Game Client guide](../../game-client.md) · [Error codes](../../error-codes.md)

`mm.v1` is the WebSocket protocol between a Game Client and Matchmaking. It uses the same framing, command envelope, Response opcode and Ping/Pong as `relay.v1` of the Game Relay Server, so one WebSocket layer can serve both.

- [How a conversation works](#how-a-conversation-works)
- [Frame](#frame)
- [Commands](#commands)
- [Response (`0x06`)](#response-0x06)
- [Events](#events)
- [Ping and Pong](#ping-and-pong)

## How a conversation works

1. Open the WebSocket with the subprotocol `mm.v1`. See [connection](../connection.md).
2. Send [`authenticate`](commands/authenticate.md) and wait for its Response. See [authentication](../authentication.md).
3. Send a **command**. Each command gets exactly one **Response**, matched by `request_id`.
4. The server pushes **events** at any time. Events carry no `request_id`.

A Response only says whether the command was accepted. The results arrive as events, and an event caused by a command can arrive **before or after** its Response. Do not rely on the order.

## Frame

Every WebSocket message is one **binary** frame:

| Offset | Size | Field | Value |
|---|---|---|---|
| 0 | 1 | `opcode` | Message type |
| 1 | 2 | `peer_id` | `u16` big-endian, always `0` |
| 3 | rest | `payload` | UTF-8 JSON (8 raw bytes for Ping/Pong) |

Example: `cancel_solo_match` with `{"request_id":2,"data":{}}`

```text
41 00 00 7B 22 72 65 71 75 65 73 74 5F 69 64 22 3A 32 2C 22 64 61 74 61 22 3A 7B 7D 7D
^  ^---^ ^ payload: {"request_id":2,"data":{}}
|  peer_id
opcode
```

In JavaScript:

```js
const ws = new WebSocket("ws://127.0.0.1:8080/ws/matchmaking", "mm.v1");
ws.binaryType = "arraybuffer";

let requestId = 0;
function send(opcode, data) {
  const payload = new TextEncoder().encode(JSON.stringify({ request_id: ++requestId, data }));
  const frame = new Uint8Array(3 + payload.length);
  frame[0] = opcode;            // bytes 1 and 2 stay 0 (peer_id)
  frame.set(payload, 3);
  ws.send(frame);
  return requestId;
}

ws.onmessage = ({ data }) => {
  const bytes = new Uint8Array(data);
  const opcode = bytes[0];
  if (opcode === 0x31) return;  // PONG: raw bytes, not JSON
  const message = JSON.parse(new TextDecoder().decode(bytes.subarray(3)));
  if (opcode === 0x06) {
    console.log("response", message.request_id, message.success, message.error_code);
  } else {
    console.log("event", "0x" + opcode.toString(16), message.data);
  }
};

// With authentication enabled: send(0x32, { access_token: "<access_token>" })
ws.onopen = () => send(0x32, {});
// After the response to authenticate succeeds:
// send(0x40, { game_code: "<game_code>", mode: "duel", user_data: { mmr: 1200 } });
```

## Commands

Payload:

```json
{ "request_id": 1, "data": { "game_code": "<game_code>" } }
```

Rules, all enforced with `INVALID_REQUEST`:

- `request_id` is a non-zero `u32`. Use a new value for every command.
- `data` is a required JSON object; it may be empty.
- Unknown keys outside `data` are ignored. Unknown keys inside `data` are rejected. Duplicate `request_id` or `data` keys are rejected.
- JSON nested deeper than 16 levels is rejected.
- A frame may not exceed `WS_MAX_MESSAGE_BYTES` (default 4096), or the connection closes with `1009`.

### Authentication

| Opcode | Command | Purpose |
|---|---|---|
| `0x32` | [`authenticate`](commands/authenticate.md) | Required first, once |

### Games

| Opcode | Command | Purpose |
|---|---|---|
| `0x33` | [`list_games`](commands/list_games.md) | List games |

### Solo Match

| Opcode | Command | Purpose |
|---|---|---|
| `0x40` | [`find_solo_match`](commands/find_solo_match.md) | Enter the queue |
| `0x41` | [`cancel_solo_match`](commands/cancel_solo_match.md) | Leave the queue |
| `0x4B` | [`list_solo_match_modes`](commands/list_solo_match_modes.md) | List modes |

### Team Match

| Opcode | Command | Purpose |
|---|---|---|
| `0x42` | [`create_team_match`](commands/create_team_match.md) | Create a team |
| `0x43` | [`join_team_match`](commands/join_team_match.md) | Join with an invite code |
| `0x44` | [`leave_team_match`](commands/leave_team_match.md) | Leave the team |
| `0x45` | [`find_team_match`](commands/find_team_match.md) | Start the ready check |
| `0x46` | [`cancel_team_match`](commands/cancel_team_match.md) | Cancel ready check or search |
| `0x47` | [`team_match_ready`](commands/team_match_ready.md) | Answer the ready check |
| `0x48` | [`rotate_team_match_code`](commands/rotate_team_match_code.md) | New invite code |
| `0x49` | [`team_match_return`](commands/team_match_return.md) | Back from a match |
| `0x4A` | [`kick_team_match_member`](commands/kick_team_match_member.md) | Remove a member |
| `0x4C` | [`list_team_match_modes`](commands/list_team_match_modes.md) | List modes |

### Custom Match

| Opcode | Command | Purpose |
|---|---|---|
| `0x50` | [`create_custom_match`](commands/create_custom_match.md) | Create a room |
| `0x51` | [`join_custom_match`](commands/join_custom_match.md) | Join a room |
| `0x52` | [`list_custom_matches`](commands/list_custom_matches.md) | List public rooms |
| `0x53` | [`leave_custom_match`](commands/leave_custom_match.md) | Leave the room |
| `0x54` | [`kick_custom_match_member`](commands/kick_custom_match_member.md) | Remove a player |
| `0x55` | [`rotate_custom_match_code`](commands/rotate_custom_match_code.md) | New invite code |
| `0x56` | [`change_custom_match_team`](commands/change_custom_match_team.md) | Switch team |
| `0x57` | [`add_custom_match_bot`](commands/add_custom_match_bot.md) | Add a bot |
| `0x58` | [`remove_custom_match_bot`](commands/remove_custom_match_bot.md) | Remove a bot |
| `0x59` | [`start_custom_match`](commands/start_custom_match.md) | Start the ready check |
| `0x5A` | [`custom_match_ready`](commands/custom_match_ready.md) | Answer the ready check |
| `0x5B` | [`custom_match_return`](commands/custom_match_return.md) | Back from a match |
| `0x5C` | [`list_custom_match_modes`](commands/list_custom_match_modes.md) | List modes |

## Response (`0x06`)

```json
{
  "request_id": 1,
  "action": "FIND_SOLO_MATCH",
  "success": true,
  "error_code": null,
  "error_message": null,
  "data": null
}
```

| Field | Type | Description |
|---|---|---|
| `request_id` | integer or null | Echo of the command; `null` if it could not be read |
| `action` | string or null | Command name in upper case; `null` for an unknown opcode |
| `success` | boolean | Whether the command was accepted |
| `error_code` | string or null | [Error code](../../error-codes.md) on failure |
| `error_message` | string or null | Human-readable text on failure |
| `data` | object or null | Only [`authenticate`](commands/authenticate.md), [`list_games`](commands/list_games.md), [`list_custom_matches`](commands/list_custom_matches.md) and the `list_*_modes` commands return data |

A protocol error:

```json
{"request_id":null,"action":null,"success":false,"error_code":"INVALID_FRAME","error_message":"invalid frame","data":null}
```

The connection stays open after `INVALID_FRAME` and `INVALID_REQUEST`.

## Events

Payload: `{ "data": { ... } }`.

| Opcode | Event | Meaning |
|---|---|---|
| `0x60` | [`queued`](events/queued.md) | Ticket entered the queue |
| `0x61` | [`canceled`](events/canceled.md) | Ticket cancelled |
| `0x62` | [`match_found`](events/match_found.md) | Server address and join token |
| `0x63` | [`match_failed`](events/match_failed.md) | Queued ticket failed |
| `0x68` | [`team_match_updated`](events/team_match_updated.md) | Full team state |
| `0x69` | [`team_match_invite`](events/team_match_invite.md) | Team invite code |
| `0x6A` | [`team_match_left`](events/team_match_left.md) | You left the team |
| `0x70` | [`custom_match_updated`](events/custom_match_updated.md) | Full room state |
| `0x71` | [`custom_match_invite`](events/custom_match_invite.md) | Room invite code |
| `0x72` | [`custom_match_left`](events/custom_match_left.md) | You left the room |
| `0x73` | [`custom_match_start_failed`](events/custom_match_start_failed.md) | Allocation failed |

## Ping and Pong

`PING` (`0x30`) carries exactly 8 bytes chosen by the client, not JSON. The server answers `PONG` (`0x31`) with the same 8 bytes and sends no Response.

```text
client → 30 00 00 01 02 03 04 05 06 07 08
server → 31 00 00 01 02 03 04 05 06 07 08
```

The server also sends a WebSocket-level ping every 15 seconds; WebSocket libraries answer it automatically.
