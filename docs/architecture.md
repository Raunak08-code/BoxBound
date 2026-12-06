# Architecture

```mermaid
flowchart LR
  subgraph client[Browser]
    UI[React UI and canvas]
    SDK[Firebase Auth SDK]
  end
  Identity[Firebase Authentication]
  Go[Go HTTP API and Sokoban engine]
  Pg[(PostgreSQL)]
  UI <-->|ID token on protected calls| Go
  SDK <-->|Google sign-in / guest auth| Identity
  Go -->|Verify ID token and claims| Identity
  Go <--> Pg
  Vite[Vite dev server] -. /api proxy .-> Go
```

## Runtime responsibilities

- React renders the board and accepts keyboard/touch input. It does not calculate legal moves, push boxes, solve boards, or validate completion.
- Firebase Auth issues guest and Google identity tokens. The client does not use Firestore for application data.
- Go verifies each protected request, derives the player UID from verified claims, runs all game rules, and owns API contracts.
- PostgreSQL is the source of application records. Go runs versioned migrations and seeds the 50 level definitions from the authoritative Go catalog.
- In production, Vite's generated files are embedded by `go-backend/web` and served by the Go HTTP server. In development, Vite only serves the UI/HMR and proxies `/api` to Go.

## Request flow

1. The frontend starts or restores a Firebase anonymous user. A guest may link a Google account.
2. Protected requests carry `Authorization: Bearer <ID token>`.
3. Go verifies the token with Firebase Admin and stores the UID and claims in request context.
4. Session, progress, and player queries use that UID. The API does not accept a caller-selected owner ID.
5. The Go engine applies every session move. Completion replays the move sequence stored in that player's PostgreSQL session, then transactionally records progress, next-level unlock, session completion, and leaderboard values.

## Production controls

The server requires PostgreSQL and Firebase configuration at startup, exposes liveness and database readiness routes, uses JSON structured logs, request timeouts, a 64 KiB JSON body cap, configured CORS origins, security headers, and a process-local IP rate limiter. Run the service behind HTTPS. The rate limiter is process-local; deployments with multiple replicas should add a shared edge or gateway limit.
