# REST API

Base path: `/api`. JSON request bodies are limited to 64 KiB. Protected routes require a Firebase ID token in `Authorization: Bearer <token>`. Go derives player ownership from the verified token UID; do not send a `playerId` to select an owner.

## Public routes

| Method and path | Purpose |
|---|---|
| `GET /api/health/live` | Process liveness |
| `GET /api/health/ready` | PostgreSQL readiness |
| `GET /api/health` | Readiness alias |
| `GET /api/levels` | Read all seeded levels from PostgreSQL |
| `GET /api/levels/{id}` | Read one level |
| `POST /api/validate-solution` | Stateless Go replay validation |
| `GET /api/leaderboard?levelId={id}&limit=25` | Public level leaderboard; limit is 1–100 |

Solution validation accepts `{ "levelId": 1, "moves": ["U", "R"] }`. It returns replay counts and responds `422` for an invalid or unsolved sequence. This route does not save progress.

## Protected routes

| Method and path | Purpose |
|---|---|
| `POST /api/players` | Create/update the caller's display name (`{ "displayName": "Keeper" }`) |
| `GET /api/players/me` | Read or initialize the caller's player profile |
| `GET /api/progress` | Read the caller's progress |
| `GET /api/progress/{levelId}` | Read the caller's progress for one level |
| `DELETE /api/progress` | Reset the caller's progress and leaderboard entries |
| `POST /api/sessions` | Start an unlocked level (`{ "levelId": 1 }`); returns session ID and initial board |
| `GET /api/sessions` | List the caller's recent sessions |
| `POST /api/sessions/{sessionId}/move` | Apply one move (`{ "direction": "R", "expectedMoves": 4 }`) |
| `POST /api/sessions/{sessionId}/undo` | Undo one move (`{ "expectedMoves": 5 }`) |
| `POST /api/sessions/{sessionId}/abandon` | Mark an active caller-owned session restarted |
| `POST /api/progress/complete` | Verify and persist a session (`{ "sessionId": 12, "levelId": 1 }`) |
| `POST /api/migrations/local-progress` | Archive old browser-local progress under the verified UID |

Move and undo routes require the expected current move count. Go serializes updates with a row lock and returns `409` if the client's state is stale. A session ID belonging to another UID is treated as unavailable. Completion accepts no client move sequence; Go loads and replays the stored session sequence itself.

## Error responses

Errors use `{ "error": "message" }`. Common statuses are `400` invalid input, `401` missing/invalid/expired token, `403` locked level or unauthorized ownership, `404` missing resource, `409` stale session state, `422` invalid solution, `429` rate limit, and `503` readiness/dependency unavailable.
