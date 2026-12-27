# User Service contract

[← Integration guide](integration-guide.md)

The User Service is your account system. It lives outside this repository and is called only when `AUTH_MODE=enabled`. `frontend` uses it to authenticate players and read `user_data`; `admin` uses it to [save `user_data` when a match ends](game-logic-server/api/matchmaking/match-end.md). Game Clients and Game Logic Servers never call these endpoints.

## Configuration

| Variable | Meaning |
|---|---|
| `USER_SERVICE_URL` | Base URL without a path. Required on `frontend` and `admin` |
| `USER_SERVICE_SECRET` | Sent as `Authorization: Bearer <secret>` on every request |
| `USER_SERVICE_TIMEOUT_MS` | Timeout per request, default 2000 |
| `USER_SERVICE_MAX_RESPONSE_KB` | Response size limit per player, default 2048 |

The game's `game_code` is configured on the Admin page. If it is empty, the `game_id` is used.

Redirects are not followed. Every response must contain `success`, `error_code`, `error_message` and `data`; on success the two error fields are empty strings.

## Endpoints

| Endpoint | Used when |
|---|---|
| [`POST /internal/users/authenticate`](#authenticate-one-player) | Verifying one player |
| [`GET /internal/users/{user_id}/data/{game_code}`](#read-one-players-data) | Reading one player's data |
| [`PUT /internal/users/{user_id}/data/{game_code}`](#write-one-players-data) | Saving one player's data |
| [`POST /internal/users/authenticate/batch`](#authenticate-a-batch) | Starting a Custom Match with several humans |
| [`GET /internal/data/{game_code}?user_ids=`](#read-a-batch) | Starting a Custom Match with several humans |
| [`PUT /internal/data/{game_code}`](#write-a-batch) | Match end with several players |

`user_data` is read only when a search starts (Solo, Team) or when a match starts (Custom). Creating or joining a room or team only authenticates.

## Authenticate one player

```http
POST /internal/users/authenticate
Authorization: Bearer <USER_SERVICE_SECRET>
Content-Type: application/json

{"access_token":"<access_token>","game_code":"chess"}
```

```json
{"success":true,"error_code":"","error_message":"","data":{"user_id":"usr_1001"}}
```

Rejected (HTTP 403):

```json
{"success":false,"error_code":"INVALID_TOKEN","error_message":"Your session has expired","data":null}
```

## Read one player's data

```http
GET /internal/users/usr_1001/data/chess
Authorization: Bearer <USER_SERVICE_SECRET>
```

```json
{"success":true,"error_code":"","error_message":"","data":{"user_data":{"mmr":1500},"version":7}}
```

`user_data` must be a JSON object (`{}` for a new player) and `version` a non-negative integer.

## Write one player's data

```http
PUT /internal/users/usr_1001/data/chess
Authorization: Bearer <USER_SERVICE_SECRET>
Content-Type: application/json

{"user_data":{"mmr":1510},"version":7}
```

```json
{"success":true,"error_code":"","error_message":"","data":{}}
```

`version` is the one read when the match started. If the stored data has changed since, reject the write (for example HTTP 409 `DATA_CONFLICT`); Matchmaking drops the new data and logs it.

## Authenticate a batch

```http
POST /internal/users/authenticate/batch
Authorization: Bearer <USER_SERVICE_SECRET>
Content-Type: application/json

{"game_code":"chess","access_tokens":["<token 1>","<token 2>"]}
```

`data` is an array with one item per token:

```json
{"success":true,"error_code":"","error_message":"","data":[
  {"success":true,"error_code":"","error_message":"","data":{"user_id":"usr_1001"}},
  {"success":false,"error_code":"INVALID_TOKEN","error_message":"Your session has expired","data":null}
]}
```

## Read a batch

```http
GET /internal/data/chess?user_ids=usr_1001%2Cusr_1002
Authorization: Bearer <USER_SERVICE_SECRET>
```

```json
{"success":true,"error_code":"","error_message":"","data":[
  {"user_id":"usr_1001","success":true,"error_code":"","error_message":"","data":{"user_data":{"mmr":1500},"version":7}},
  {"user_id":"usr_1002","success":true,"error_code":"","error_message":"","data":{"user_data":{},"version":0}}
]}
```

## Write a batch

```http
PUT /internal/data/chess
Authorization: Bearer <USER_SERVICE_SECRET>
Content-Type: application/json

{"items":[
  {"user_id":"usr_1001","user_data":{"mmr":1510},"version":7},
  {"user_id":"usr_1002","user_data":{"mmr":1490},"version":0}
]}
```

```json
{"success":true,"error_code":"","error_message":"","data":[
  {"user_id":"usr_1001","success":true,"error_code":"","error_message":"","data":{}},
  {"user_id":"usr_1002","success":false,"error_code":"DATA_CONFLICT","error_message":"Data changed","data":null}
]}
```

## Batch rules

- At most 20 players per batch; a write batch is also at most 40 MiB.
- The result array must contain exactly as many items as requested.
- Results are matched by `user_id`, not by order. For authentication, the `data.user_id` of each successful item is compared with the room member's `user_id`. Failed authentication items carry no `user_id`, so per-player error codes in the logs may be inaccurate when one batch has several failures.
- Items answered with `BATCH_LIMIT_EXCEEDED` are resent in a later batch.
- For authentication and reads, an item answered with `INTERNAL_ERROR` is retried once. Writes are not retried.
- If any player cannot be authenticated or read, the Custom Match does not start.
- A Custom Match room with a single human uses the single-player endpoints.

## Errors

| HTTP and `error_code` | Result for the player |
|---|---|
| 403 `INVALID_TOKEN` | `INVALID_TOKEN`; the connection is closed only if it was not yet authenticated |
| 403 `USER_BANNED` | `USER_BANNED`; the connection is closed |
| 401 `UNAUTHORIZED` (service secret), any other error, timeout, or a malformed response | `INTERNAL_ERROR`; the connection stays open |

For `INVALID_TOKEN` and `USER_BANNED`, your `error_message` is shown to the player verbatim, so put only public text in it. If it is empty, blank, or contains the submitted token or the service secret, a default message is used. Technical failures always use a generic message.
