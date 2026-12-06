# PostgreSQL schema

Go applies the ordered SQL files in `go-backend/migrations/` and records applied versions in `schema_migrations`. Level definitions are seeded from `internal/engine/levels_data.go` on server startup. The API reads the level catalog from PostgreSQL; the Go engine uses its catalog for deterministic replay.

| Table | Purpose |
|---|---|
| `players` | Firebase UID and display name |
| `levels` | Level metadata and JSON layout |
| `player_progress` | Verified completion, unlock state, best moves/time/pushes, and stars |
| `game_sessions` | Owner, level, active/completed/restarted state, server move sequence, elapsed time, and timestamps |
| `leaderboard` | Per-player level bests updated with progress in the same transaction |
| `schema_migrations` | Applied migration versions |
| `legacy_import_records` | Read-only archive of old Firestore and browser-local records |

Player IDs are Firebase UIDs. Foreign keys link progress, sessions, and leaderboard rows to players and levels. Progress and completion writes use transactions. Session updates lock the caller-owned row. SQL uses positional parameters.

`player_progress.verified` distinguishes Go-replayed records from retained historical records. The Firestore migration utility promotes a historic score only when its stored direction sequence replays successfully in Go and has the expected move count. Historical best times remain in `legacy_import_records`; the migration does not treat client-supplied old times as server-verified leaderboard times.
