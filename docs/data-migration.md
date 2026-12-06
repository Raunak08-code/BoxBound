# Existing data migration

The migration keeps the old Firestore source unchanged and writes a PostgreSQL archive. It never deletes Firestore documents. Review and back up both systems before retiring the old Firebase data.

## Import Firestore documents

Set `DATABASE_URL`, `FIREBASE_PROJECT_ID`, and Google Application Default Credentials (usually `GOOGLE_APPLICATION_CREDENTIALS` locally). The credential needs read access to the old Firestore collections and access to the target PostgreSQL database.

```bash
cd go-backend
go run ./cmd/migrate-firestore
```

The tool runs current PostgreSQL migrations, seeds levels, reads `users`, each user's `levels` and `sessions`, and the root `leaderboard` collection, then archives each document in `legacy_import_records`. It prints JSON counts. Re-running it is safe and updates the matching archive records.

For leaderboard records with `verifiedMoves`, the tool replays the directions with the Go engine and checks the move count. Valid sequences create verified progress in PostgreSQL. Old timer values are retained only inside the source archive; they are not used for new leaderboard rankings. Level completions without a replayable sequence remain archived and do not unlock levels automatically. Players can clear those levels again to establish verified progress.

Each browser's previous `boxbound_progress_v1` local-storage record is archived by the frontend after the user authenticates. The browser removes that key only after Go confirms the archive write. The source record remains available in `legacy_import_records` under the verified UID.

## Review before cutover

Compare the importer JSON counts with the old application and inspect the archive without modifying it. Example read-only checks:

```sql
SELECT collection_name, count(*)
FROM legacy_import_records
GROUP BY collection_name
ORDER BY collection_name;

SELECT count(*) FROM player_progress WHERE verified = TRUE;
```

The importer needs live Firebase Admin credentials and a reachable source Firestore plus target PostgreSQL. Those were not available in the implementation workspace, so no live data was read and no migration counts are claimed here. Keep the Firebase project and its Firestore records until an operator runs and verifies this procedure against the real project.
