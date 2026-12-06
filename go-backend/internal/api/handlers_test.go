package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/darrstudios/boxbound/internal/auth"
	"github.com/darrstudios/boxbound/internal/db"
	"github.com/darrstudios/boxbound/internal/engine"
)

type testVerifier struct{}

func (testVerifier) VerifyIDToken(_ context.Context, token string) (auth.Identity, error) {
	if !strings.HasPrefix(token, "uid:") {
		return auth.Identity{}, errors.New("invalid token")
	}
	return auth.Identity{UID: strings.TrimPrefix(token, "uid:"), Name: "Test Keeper"}, nil
}

type testStore struct {
	requestedUID string
	completion   db.CompletionRecord
	moves        []engine.Direction
	sessionOwner string
}

func (s *testStore) Ping(context.Context) error { return nil }
func (s *testStore) UpsertPlayer(_ context.Context, id, name string) (db.Player, error) {
	s.requestedUID = id
	return db.Player{ID: id, DisplayName: name}, nil
}
func (s *testStore) GetPlayer(_ context.Context, id string) (db.Player, error) {
	s.requestedUID = id
	return db.Player{ID: id, DisplayName: "Test Keeper"}, nil
}
func (s *testStore) GetProgress(_ context.Context, id string) ([]db.LevelProgress, error) {
	s.requestedUID = id
	return []db.LevelProgress{{PlayerID: id, LevelID: 1, Unlocked: true}}, nil
}
func (s *testStore) StartSession(_ context.Context, id string, _ int) (int64, error) {
	s.requestedUID = id
	s.sessionOwner = id
	return 42, nil
}
func (s *testStore) GetSessions(context.Context, string, int) ([]db.GameSession, error) {
	return []db.GameSession{}, nil
}
func (s *testStore) ApplySessionMove(context.Context, int64, string, int, engine.Direction) (db.SessionState, error) {
	return db.SessionState{}, nil
}
func (s *testStore) UndoSessionMove(context.Context, int64, string, int) (db.SessionState, error) {
	return db.SessionState{}, nil
}
func (s *testStore) GetSessionMoves(_ context.Context, _ int64, playerID string) (int, string, []engine.Direction, error) {
	if s.sessionOwner != "" && s.sessionOwner != playerID {
		return 0, "", nil, db.ErrSessionUnavailable
	}
	moves := s.moves
	if moves == nil {
		moves = []engine.Direction{"U", "R", "R", "R", "D", "D", "R", "D", "L"}
	}
	return 1, "in_progress", moves, nil
}
func (s *testStore) AbandonSession(context.Context, int64, string) error { return nil }
func (s *testStore) ResetProgress(_ context.Context, id string) error {
	s.requestedUID = id
	return nil
}
func (s *testStore) SaveVerifiedCompletion(_ context.Context, record db.CompletionRecord) (db.LevelProgress, error) {
	s.completion = record
	return db.LevelProgress{PlayerID: record.PlayerID, LevelID: record.LevelID, Completed: true}, nil
}
func (s *testStore) GetLeaderboard(context.Context, int, int) ([]db.LeaderboardEntry, error) {
	return []db.LeaderboardEntry{}, nil
}
func (s *testStore) GetLevels(context.Context) ([]engine.LevelDefinition, error) {
	return engine.Levels, nil
}
func (s *testStore) GetLevel(_ context.Context, id int) (engine.LevelDefinition, error) {
	level, ok := engine.GetLevelByID(id)
	if !ok {
		return engine.LevelDefinition{}, db.ErrNotFound
	}
	return level, nil
}
func (s *testStore) ArchiveLegacyRecord(context.Context, string, string, string, []byte) error {
	return nil
}

func authorizedRequest(method, path, token, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer uid:"+token)
	}
	req.Header.Set("Content-Type", "application/json")
	return req
}

func TestProtectedProgressRequiresToken(t *testing.T) {
	server := NewServer(&testStore{}, testVerifier{})
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, authorizedRequest(http.MethodGet, "/api/progress", "", ""))
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", res.Code)
	}
}

func TestProgressUsesVerifiedUIDInsteadOfQueryParameter(t *testing.T) {
	store := &testStore{}
	server := NewServer(store, testVerifier{})
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, authorizedRequest(http.MethodGet, "/api/progress?playerId=victim", "alice", ""))
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", res.Code, res.Body.String())
	}
	if store.requestedUID != "alice" {
		t.Fatalf("store lookup used %q instead of verified UID", store.requestedUID)
	}
}

func TestSessionOwnerComesFromVerifiedToken(t *testing.T) {
	store := &testStore{}
	server := NewServer(store, testVerifier{})
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, authorizedRequest(http.MethodPost, "/api/sessions", "alice", `{"levelId":1}`))
	if res.Code != http.StatusCreated || store.requestedUID != "alice" || store.sessionOwner != "alice" {
		t.Fatalf("session did not use verified UID: status=%d uid=%q body=%s", res.Code, store.requestedUID, res.Body.String())
	}
	res = httptest.NewRecorder()
	mux.ServeHTTP(res, authorizedRequest(http.MethodPost, "/api/sessions", "alice", `{"levelId":1,"playerId":"victim"}`))
	if res.Code != http.StatusBadRequest {
		t.Fatalf("client-supplied playerId should be rejected, got %d", res.Code)
	}
}

func TestCompletionUsesVerifiedUIDAndRejectsClientIdentity(t *testing.T) {
	store := &testStore{}
	store.sessionOwner = "alice"
	server := NewServer(store, testVerifier{})
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)
	body := `{"sessionId":42,"levelId":1}`
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, authorizedRequest(http.MethodPost, "/api/progress/complete", "alice", body))
	if res.Code != http.StatusOK {
		t.Fatalf("valid completion expected 200, got %d: %s", res.Code, res.Body.String())
	}
	if store.completion.PlayerID != "alice" || store.completion.SessionID != 42 {
		t.Fatalf("completion did not use verified identity and supplied session: %#v", store.completion)
	}

	forged := strings.TrimSuffix(body, "}") + `,"playerId":"victim"}`
	res = httptest.NewRecorder()
	mux.ServeHTTP(res, authorizedRequest(http.MethodPost, "/api/progress/complete", "alice", forged))
	if res.Code != http.StatusBadRequest {
		t.Fatalf("forged playerId should be rejected, got %d", res.Code)
	}
}

func TestCannotCompleteAnotherPlayersSession(t *testing.T) {
	store := &testStore{sessionOwner: "victim"}
	server := NewServer(store, testVerifier{})
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, authorizedRequest(http.MethodPost, "/api/progress/complete", "alice", `{"sessionId":42,"levelId":1}`))
	if res.Code != http.StatusNotFound {
		t.Fatalf("cross-player session should be hidden, got %d", res.Code)
	}
	if store.completion.PlayerID != "" {
		t.Fatal("cross-player completion reached persistence")
	}
}

func TestInvalidSolutionCannotBeSaved(t *testing.T) {
	store := &testStore{}
	server := NewServer(store, testVerifier{})
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)
	store.moves = []engine.Direction{"X"}
	body := `{"sessionId":42,"levelId":1}`
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, authorizedRequest(http.MethodPost, "/api/progress/complete", "alice", body))
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid solution expected 422, got %d", res.Code)
	}
	if store.completion.PlayerID != "" {
		t.Fatal("invalid solution reached persistence")
	}
}
