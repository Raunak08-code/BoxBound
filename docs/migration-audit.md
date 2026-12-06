# Backend consolidation audit

Audit date: 2026-11-21

## Current architecture

- The browser UI is React 19 + TypeScript. Vite builds the client, but `server.ts` currently starts an Express process in both development and production.
- The Express server serves the Vite middleware/static bundle and has three routes: `GET /api/health`, `GET /api/levels`, and `POST /api/validate-solution`.
- The browser does not load levels from either server. `src/engine/levels.ts` and `src/engine/levels40Data.ts` supply all 50 levels, and `src/engine/sokoban.ts` applies and validates moves locally.
- `src/services/progressService.ts` uses browser local storage and Firestore for profiles, progress, sessions, and leaderboards. It calls the Express validation endpoint at completion, but falls back to the TypeScript replay validator after most network/server errors. The Firestore persistence path trusts client-side completion state after this fallback.
- `go-backend/` is an independent Go 1.22 module with a standard-library HTTP server, another set of 50 levels, another Sokoban engine, PostgreSQL persistence, one SQL schema, and engine tests.
- The Go service currently starts without PostgreSQL in stateless mode. Persisted API routes return service-unavailable if no store is configured, except completion can return a successful unpersisted result.

## Existing API contracts

| Route | Current handler | Current contract / issue |
|---|---|---|
| `GET /api/health` | Express and Go | Different response shapes. Go reports `dbConnected` as `store != nil`, not a readiness probe. |
| `GET /api/levels` | Express and Go | Both return levels, but level data is not fetched by the current UI. Go detail lookup is `?id=`, not `/api/levels/{id}`. |
| `POST /api/validate-solution` | Express and Go | Express expects `{levelId, moveSequence}`; Go expects `{levelId, moves}`. The current frontend calls Express with `moveSequence`. |
| `POST /api/players` | Go only | Accepts caller-supplied `id` and display name; no authentication. |
| `GET /api/progress?playerId=` | Go only | Accepts caller-supplied player identity; no ownership check. |
| `POST /api/sessions` | Go only | Accepts caller-supplied player identity; no ownership check. |
| `POST /api/progress/complete` | Go only | Accepts caller-supplied player ID and display name; no authentication; may report success without persistence. |
| `GET /api/leaderboard?levelId=` | Go only | Public query, requires PostgreSQL. |

## Duplicate logic and level data

- TypeScript engine: `src/engine/sokoban.ts`; used by `App.tsx`, `progressService.ts`, and `server.ts`.
- TypeScript level catalog: `src/engine/levels.ts` plus generated levels in `src/engine/levels40Data.ts`.
- Go engine and catalog: `go-backend/internal/engine/sokoban.go`, `types.go`, and `levels_data.go`.
- Both catalogs declare 50 levels. They are maintained separately and have no automated cross-language parity check. The frontend uses levels and rules even when the API is available.
- The UI needs immediate visual movement and undo. During migration it may retain presentation state, but progress and completion must only change after a successful Go response.

## PostgreSQL and Go gaps

- `go-backend/migrations/001_init.sql` defines players, levels, progress, sessions, and a leaderboard table. It has primary/foreign keys and some indexes, but only a single `IF NOT EXISTS` schema script; no migration version tracking exists.
- `go-backend/internal/db/postgres.go` uses parameterized SQL and a transaction for completion. It creates/updates players from completion request values, stores completion sessions, and stores a denormalized leaderboard. Caller identity is not verified.
- `go-backend/internal/api/handlers.go` uses wildcard CORS, has no auth, rate limiting, request body cap, or structured error policy, and leaks internal SQL errors in JSON responses.
- There are no API, auth, authorization, or repository tests. The only Go tests cover engine integrity and a basic movement/undo case.
- Server startup logs and continues if a configured database cannot connect, which does not meet the requested production fail-closed behavior.

## Firebase and browser data

- `src/services/firebase.ts` initializes Firebase Authentication and Firestore from `firebase-applet-config.json`.
- Google sign-in is handled by Firebase Auth in `src/App.tsx` and `src/services/firebase.ts`.
- Firestore profile, progress, session, and leaderboard reads/writes live in `src/services/progressService.ts`.
- Browser local storage keeps progress, settings, guest name, and last-played level. These records have no server-side identity and can only be safely merged after a verified user signs in.
- `firestore.rules`, `firestore.rules.test.ts`, `security_spec.md`, and `firebase-blueprint.json` describe the old Firestore data model. The repository has no Firebase Admin service-account credentials or Firestore export. Existing cloud records cannot be inventoried or migrated/verified from this checkout.
- The Firebase web config is a client configuration, not an Admin credential. A server-side verifier must use a configured workload identity or secret file/environment and must never receive a committed service-account key.

## Node and dependency inventory

- Node backend: `server.ts`; `package.json` scripts `dev` and `start`; runtime packages `express` and `tsx`, plus `@types/express` for types.
- Frontend/build packages include React, React DOM, Vite, the React/Tailwind Vite plugins, Tailwind, TypeScript, and UI/audio dependencies.
- `dotenv`, `@google/genai`, `@firebase/eslint-plugin-security-rules`, and some lint packages appear unused by current application imports; remove only after config/import audit.
- `bun.lock` is the only checked-in package lock. There is no `node_modules/` directory in the workspace.
- `.env.example` contains `GEMINI_API_KEY` and `APP_URL` references; the current app code does not read either. `.gitignore` excludes build output, dependencies, logs, and `.env*` except `.env.example`.

## Files implicated by the migration

- Go: `go-backend/cmd/server/main.go`, `internal/api/handlers.go`, `internal/db/postgres.go`, `internal/engine/*`, `migrations/*`, and `go.mod`.
- Frontend: `src/App.tsx`, `src/services/progressService.ts`, `src/services/firebase.ts`, `src/engine/*`, and leaderboard/progress/session UI components.
- Node/build: `server.ts`, `package.json`, `vite.config.ts`, `tsconfig.json`, and `bun.lock`.
- Docs and obsolete Firebase data config: `README.md`, this audit, `firestore.rules*`, `security_spec.md`, `firebase-blueprint.json`, and `.env.example`.
- Preserve `src/components/*`, `src/audio/*`, `src/index.css`, artwork, and the existing UI unless specific frontend API contract changes require edits.

## Risks and breaking changes

1. Authentication and API contracts will change: protected Go requests will require a Firebase ID token, and the frontend must stop sending player IDs as identity.
2. Cloud Firestore and local browser progress must not be discarded. No cloud export or Admin credential is available to validate a Firestore-to-PostgreSQL import. A migration/export procedure must be documented and verified before removing old Firestore writes or rules.
3. Current levels and gameplay are client-loaded. Switching to API-loaded levels requires proving that every Go layout and metadata entry matches the current presentation catalog.
4. Production startup must fail when required PostgreSQL/auth configuration is unavailable; this will change today's stateless startup behavior.
5. The repo has only one README target going forward: root `README.md`. `go-backend/README.md` was removed per the user's previous instruction and must not be recreated.

## Baseline checks

Run from the repository state before migration:

- `go test ./...` in `go-backend/`: failed for API/DB/server packages because `go.sum` is absent and `github.com/lib/pq` has no recorded checksum. `internal/engine` passed; `migrations` has no test files.
- `go vet ./...` in `go-backend/`: same missing checksum failure.
- `npm run lint`: failed because frontend dependencies are not installed (`tsc: not found`).
- `npm run build`: failed because frontend dependencies are not installed (`vite: not found`).
- No PostgreSQL service, Firebase Admin credentials, Firestore export, browser test setup, or integration test suite is present in the workspace.

## Checkpoint

The workspace snapshot is `/tmp/boxbound-pre-migration.tar.gz` (69 archive entries, excluding `.git`, `node_modules`, and build output). A Git commit/stash checkpoint could not be created because the sandbox mounts `.git` read-only. The pre-existing worktree change `D go-backend/README.md` is retained from the user's earlier request.
