package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	firebase "firebase.google.com/go/v4"
	"github.com/darrstudios/boxbound/internal/db"
	"github.com/darrstudios/boxbound/internal/engine"
)

type report struct {
	UsersArchived           int `json:"usersArchived"`
	ProgressRecordsArchived int `json:"progressRecordsArchived"`
	SessionsArchived        int `json:"sessionsArchived"`
	LeaderboardRecords      int `json:"leaderboardRecordsArchived"`
	SolutionsReverified     int `json:"solutionsReverified"`
	UnverifiedCompletions   int `json:"unverifiedCompletionsArchived"`
}

func main() {
	projectID := strings.TrimSpace(os.Getenv("FIREBASE_PROJECT_ID"))
	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if projectID == "" || databaseURL == "" {
		log.Fatal("FIREBASE_PROJECT_ID and DATABASE_URL are required")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	store, err := db.Open(ctx, databaseURL)
	if err != nil {
		log.Fatalf("connect to PostgreSQL: %v", err)
	}
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		log.Fatalf("apply PostgreSQL migrations: %v", err)
	}
	if err := store.SeedLevels(ctx, engine.Levels); err != nil {
		log.Fatalf("seed Go levels: %v", err)
	}

	app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: projectID})
	if err != nil {
		log.Fatalf("initialize Firebase Admin: %v", err)
	}
	firestoreClient, err := app.Firestore(ctx)
	if err != nil {
		log.Fatalf("connect to source Firestore: %v", err)
	}
	defer firestoreClient.Close()

	result := report{}
	users, err := firestoreClient.Collection("users").Documents(ctx).GetAll()
	if err != nil {
		log.Fatalf("read Firestore users: %v", err)
	}
	for _, userDoc := range users {
		uid := userDoc.Ref.ID
		data := userDoc.Data()
		name, _ := data["username"].(string)
		if _, err := store.UpsertPlayer(ctx, uid, nameOrKeeper(name)); err != nil {
			log.Fatalf("preserve player %q: %v", uid, err)
		}
		if err := archive(store, ctx, "users", uid, uid, data); err != nil {
			log.Fatalf("archive user %q: %v", uid, err)
		}
		result.UsersArchived++

		levelDocs, err := userDoc.Ref.Collection("levels").Documents(ctx).GetAll()
		if err != nil {
			log.Fatalf("read progress for player %q: %v", uid, err)
		}
		for _, levelDoc := range levelDocs {
			if err := archive(store, ctx, "users/levels", uid, levelDoc.Ref.ID, levelDoc.Data()); err != nil {
				log.Fatalf("archive progress for player %q: %v", uid, err)
			}
			result.ProgressRecordsArchived++
		}

		sessionDocs, err := userDoc.Ref.Collection("sessions").Documents(ctx).GetAll()
		if err != nil {
			log.Fatalf("read sessions for player %q: %v", uid, err)
		}
		for _, sessionDoc := range sessionDocs {
			if err := archive(store, ctx, "users/sessions", uid, sessionDoc.Ref.ID, sessionDoc.Data()); err != nil {
				log.Fatalf("archive session for player %q: %v", uid, err)
			}
			result.SessionsArchived++
		}
	}

	leaderboardDocs, err := firestoreClient.Collection("leaderboard").Documents(ctx).GetAll()
	if err != nil {
		log.Fatalf("read Firestore leaderboard: %v", err)
	}
	for _, entryDoc := range leaderboardDocs {
		data := entryDoc.Data()
		uid, _ := data["playerId"].(string)
		if uid == "" {
			uid = "unassigned"
		}
		if err := archive(store, ctx, "leaderboard", uid, entryDoc.Ref.ID, data); err != nil {
			log.Fatalf("archive leaderboard entry %q: %v", entryDoc.Ref.ID, err)
		}
		result.LeaderboardRecords++

		levelID, ok := integer(data["levelId"])
		if !ok || levelID < 1 || levelID > len(engine.Levels) || uid == "unassigned" {
			result.UnverifiedCompletions++
			continue
		}
		moveString, ok := data["verifiedMoves"].(string)
		if !ok || moveString == "" || len(moveString) > 2000 {
			result.UnverifiedCompletions++
			continue
		}
		moves := make([]engine.Direction, 0, len(moveString))
		for _, direction := range moveString {
			moves = append(moves, engine.Direction(strings.ToUpper(string(direction))))
		}
		level, _ := engine.GetLevelByID(levelID)
		replay := engine.VerifySolutionReplay(level, moves)
		bestMoves, hasBestMoves := integer(data["bestMoves"])
		if !replay.Valid || !hasBestMoves || replay.Moves != bestMoves {
			result.UnverifiedCompletions++
			continue
		}
		if _, err := store.UpsertPlayer(ctx, uid, nameOrKeeper(stringValue(data["username"]))); err != nil {
			log.Fatalf("ensure imported leaderboard player %q: %v", uid, err)
		}
		if err := store.ImportVerifiedProgress(ctx, uid, levelID, replay.Moves, replay.Pushes); err != nil {
			log.Fatalf("import verified progress for player %q, level %d: %v", uid, levelID, err)
		}
		result.SolutionsReverified++
	}

	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(result); err != nil {
		log.Fatal(fmt.Errorf("write migration report: %w", err))
	}
}

func archive(store *db.Store, ctx context.Context, collection, playerID, recordID string, value map[string]interface{}) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return store.ArchiveLegacyRecord(ctx, collection, playerID, recordID, data)
}

func integer(value interface{}) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case int32:
		return int(number), true
	case int64:
		return int(number), true
	case float64:
		return int(number), number == float64(int(number))
	default:
		return 0, false
	}
}

func stringValue(value interface{}) string {
	text, _ := value.(string)
	return text
}

func nameOrKeeper(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "Keeper"
	}
	return name
}
