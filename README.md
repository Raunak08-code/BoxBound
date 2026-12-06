# BOXBOUND

BOXBOUND is a 50-level Sokoban puzzle game by DARR STUDIOS. The React interface provides the board, controls, animation, sound, settings, level selection, and leaderboard screens. The Go service is the only application backend and the only game-rules engine. PostgreSQL stores players, levels, sessions, verified progress, and leaderboard results. Firebase Authentication provides Google and anonymous identities; Go verifies each Firebase ID token.

## Architecture

```mermaid
flowchart LR
  Browser[React + TypeScript + Vite]
  Auth[Firebase Authentication]
  API[Go REST API + Sokoban engine]
  DB[(PostgreSQL)]
  Browser -->|Bearer Firebase ID token| API
  Browser <-->|Google / guest sign-in| Auth
  API -->|Verify token| Auth
  API <--> DB
```

In development, Vite serves the frontend and proxies `/api` to Go. For production, Vite builds the frontend into `go-backend/web/dist`; Go embeds and serves those files alongside the REST API. Node.js is used for frontend development and building only.

See [architecture](docs/architecture.md), [API reference](docs/api.md), [database notes](docs/database.md), [authentication flow](docs/authentication.md), and [data migration guide](docs/data-migration.md).

## Requirements

- Go 1.26 or newer
- Node.js 24.12 or newer and npm
- PostgreSQL
- A Firebase project with Google and Anonymous Authentication providers enabled
- Firebase Admin credentials through Application Default Credentials or `GOOGLE_APPLICATION_CREDENTIALS`

## Configure and run

Copy `.env.example` to `.env`, then set the PostgreSQL URL, Firebase project ID, credential path or workload identity, and allowed browser origins. The Go server reads process environment variables; source `.env` in your shell or use your deployment's environment/secret manager.

```bash
set -a
source .env
set +a

cd go-backend
go run ./cmd/server
```

In another terminal, from the repository root:

```bash
npm ci
npm run dev
```

Open [http://localhost:5173](http://localhost:5173). The Go API listens on port `8080` by default. Vite proxies API requests to `GO_API_PROXY_TARGET` (default `http://127.0.0.1:8080`). PostgreSQL and Firebase Admin configuration are required; the service exits on startup if either required integration cannot initialize.

## Production build

Build the frontend first so the static files are available for Go's `embed` step:

```bash
npm ci
npm run lint
npm run build
cd go-backend
go test ./...
go vet ./...
go build -o ../dist/boxbound ./cmd/server
```

Run `dist/boxbound` with the same runtime environment variables. It serves the frontend and API on `PORT` (default `8080`). Put HTTPS termination in a trusted proxy or platform ingress and set `ALLOWED_ORIGINS` to the actual frontend origins.

## Authentication and saved data

The browser creates an anonymous Firebase account for a guest, and guests can link a Google account. Every protected API request carries its Firebase ID token. Go verifies the token and uses the verified UID for player, session, and progress ownership; request bodies cannot select another player.

Gameplay state is advanced by Go. The browser sends each move and undo to the current session; Go returns the resulting board. On completion, Go replays the session's server-recorded move sequence and persists progress and leaderboard data in one PostgreSQL transaction. Settings and last-played level remain in browser storage. Existing local progress is first archived to PostgreSQL as an unverified legacy record after sign-in; it does not count as a verified completion until replayed in Go.

For existing Firestore data, follow [the migration guide](docs/data-migration.md) before closing access to the old Firebase project. The importer reads the source and does not delete it.

## Checks

```bash
cd go-backend && go test ./... && go vet ./...
cd .. && npm run lint && npm run build
```

PostgreSQL and Firebase integration checks need a configured test database and Firebase credentials. The current workspace does not include either service or credentials, so those end-to-end checks must run in an environment that has them.
