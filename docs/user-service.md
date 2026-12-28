# User Service contract

[← Integration guide](integration-guide.md)

The User Service is your account system. It lives outside this repository and is called only when `AUTH_MODE=enabled`. `frontend` uses it to authenticate players, check their status and read `user_data`; `admin` uses it to [save `user_data` when a match ends](game-logic-server/api/matchmaking/match-end.md). Game Clients and Game Logic Servers never call these endpoints.

## Configuration

Each API has its own variable holding the **full URL**, so the paths are yours to choose. The examples match the Account Service:

| Variable | Example |
|---|---|
| `USER_SERVICE_AUTHENTICATE_URL` | `http://host.docker.internal:8092/internal/users/authenticate` |
| `USER_SERVICE_STATUS_URL` | `http://host.docker.internal:8092/internal/users/status` |
| `USER_SERVICE_BATCH_STATUS_URL` | `http://host.docker.internal:8092/internal/users/status/batch` |
| `USER_SERVICE_DATA_URL` | `http://host.docker.internal:8092/internal/users/data` |
| `USER_SERVICE_BATCH_DATA_URL` | `http://host.docker.internal:8092/internal/users/data/batch` |
| `USER_SERVICE_HEALTHZ_URL` | `http://host.docker.internal:8092/healthz` |

All six and the secret are required on `frontend` and `admin`. Each URL must be `http` or `https`, without user info, query string or fragment.

| Variable | Meaning |
|---|---|
| `USER_SERVICE_SECRET` | Sent as `Authorization: Bearer <secret>` on every request except the health check |
| `USER_SERVICE_TIMEOUT_MS` | Timeout per request, default 2000 |
| `USER_SERVICE_MAX_RESPONSE_KB` | Response size limit per player, default 2048 |

The **User Service** page of the Admin site lists the configured URLs and checks the health URL on request.

The game's `game_code` is configured on the Admin page. It is unique and lower case, and the User Service always receives it in lower case, whatever case the Game Client sends, so it must use that form. It is sent to the status and data endpoints, never to authentication.

Redirects are not followed. Every response must contain `success`, `error_code`, `error_message` and `data`; on success the two error fields are empty strings.

## Endpoints

Paths below are those of the examples above.

| Endpoint | Used when |
|---|---|
| [`POST /internal/users/authenticate`](#authenticate-one-player) | A connection sends `authenticate` |
| [`POST /internal/users/status`](#check-one-players-status) | A Solo or Team search starts; a Custom Match with one human starts |
| [`POST /internal/users/status/batch`](#check-a-batch) | A Custom Match with several humans starts |
| [`PUT /internal/users/data`](#write-one-players-data) | Saving one player's data |
| [`PUT /internal/users/data/batch`](#write-a-batch) | Match end with several players |
| [`GET /healthz`](#health-check) | An administrator checks the connection on the Admin site |

A connection authenticates once. Matchmaking keeps the returned `user_id` and `session_id`, discards the access token, and uses the two IDs for every status check. `user_data` is read only by the status checks. Creating or joining a room or team calls nothing.

## Authenticate one player

No `game_code` is sent, so only the token and global bans are checked.

```http
POST /internal/users/authenticate
Authorization: Bearer <USER_SERVICE_SECRET>
Content-Type: application/json

{"access_token":"<access_token>"}
```

```json
{"success":true,"error_code":"","error_message":"","data":{"user_id":"usr_1001","session_id":"ses_2001"}}
```

Rejected (HTTP 403):

```json
{"success":false,"error_code":"INVALID_TOKEN","error_message":"Your session has expired","data":null}
```

## Check one player's status

```http
POST /internal/users/status
Authorization: Bearer <USER_SERVICE_SECRET>
Content-Type: application/json

{"user_id":"usr_1001","session_id":"ses_2001","game_code":"chess","read_user_data":true}
```

```json
{"success":true,"error_code":"","error_message":"","data":{"user_id":"usr_1001","session_id":"ses_2001","user_data":{"mmr":1500},"user_data_version":7}}
```

`user_data` must be a JSON object (`{}` for a new player) and `user_data_version` a non-negative integer.

## Check a batch

```http
POST /internal/users/status/batch
Authorization: Bearer <USER_SERVICE_SECRET>
Content-Type: application/json

{"game_code":"chess","items":[{"user_id":"usr_1001","session_id":"ses_2001"},{"user_id":"usr_1002","session_id":"ses_2002"}],"read_user_data":true}
```

```json
{"success":true,"error_code":"","error_message":"","data":[
  {"user_id":"usr_1001","session_id":"ses_2001","success":true,"error_code":"","error_message":"","data":{"user_data":{"mmr":1500},"user_data_version":7}},
  {"user_id":"usr_1002","session_id":"ses_2002","success":false,"error_code":"INVALID_TOKEN","error_message":"Your session has expired","data":null}
]}
```

## Write one player's data

```http
PUT /internal/users/data
Authorization: Bearer <USER_SERVICE_SECRET>
Content-Type: application/json

{"user_id":"usr_1001","game_code":"chess","user_data":{"mmr":1510},"version":7}
```

```json
{"success":true,"error_code":"","error_message":"","data":{}}
```

`version` is the one read when the match started. If the stored data has changed since, reject the write (for example HTTP 409 `DATA_CONFLICT`); Matchmaking drops the new data and logs it.

## Write a batch

```http
PUT /internal/users/data/batch
Authorization: Bearer <USER_SERVICE_SECRET>
Content-Type: application/json

{"game_code":"chess","items":[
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

## Health check

```http
GET /healthz
```

```json
{"success":true,"error_code":"","error_message":"","data":{"status":"ok"}}
```

No secret is sent. The service is healthy when it answers HTTP 200 with `success: true`.

## Batch rules

- At most 20 players per batch; a write batch is also at most 40 MiB.
- The result array must contain exactly as many items as requested.
- Status results are matched by `user_id` and `session_id`, write results by `user_id`, not by order.
- Items answered with `BATCH_LIMIT_EXCEEDED` are resent in a later batch.
- A status item answered with `INTERNAL_ERROR` is retried once. Writes are not retried.
- If any player fails the status check, the Custom Match does not start.
- A Custom Match room with a single human uses the single-player endpoints.

## Errors

| HTTP and `error_code` | Result for the player |
|---|---|
| 403 `INVALID_TOKEN` | `INVALID_TOKEN`; the connection is closed |
| 403 `USER_BANNED` | `USER_BANNED`; the connection is closed |
| 403 `ACCOUNT_ARCHIVED` or 404 `NOT_FOUND` on a status check | `ACCOUNT_ARCHIVED`; the connection is closed |
| 403 `GAME_DISABLED` on a status check | `GAME_DISABLED`; the connection stays open |
| 401 `UNAUTHORIZED` (service secret), any other error, timeout, or a malformed response | `INTERNAL_ERROR`; the connection stays open |

A batch request refused as a whole with `NOT_FOUND` means the `game_code` is unknown; nobody is disconnected. The single status check cannot tell an unknown `game_code` from an unknown player, so make sure every `game_code` exists on the User Service.

For `INVALID_TOKEN` and `USER_BANNED`, your `error_message` is shown to the player verbatim, so put only public text in it. If it is empty, blank, or contains the submitted token or the service secret, a default message is used. Technical failures always use a generic message.
