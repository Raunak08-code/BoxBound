package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/darrstudios/boxbound/internal/auth"
	"github.com/darrstudios/boxbound/internal/db"
	"github.com/darrstudios/boxbound/internal/engine"
)

type Server struct {
	store    dataStore
	verifier auth.TokenVerifier
}

type dataStore interface {
	Ping(context.Context) error
	UpsertPlayer(context.Context, string, string) (db.Player, error)
	GetPlayer(context.Context, string) (db.Player, error)
	GetProgress(context.Context, string) ([]db.LevelProgress, error)
	StartSession(context.Context, string, int) (int64, error)
	GetSessions(context.Context, string, int) ([]db.GameSession, error)
	ApplySessionMove(context.Context, int64, string, int, engine.Direction) (db.SessionState, error)
	UndoSessionMove(context.Context, int64, string, int) (db.SessionState, error)
	GetSessionMoves(context.Context, int64, string) (int, string, []engine.Direction, error)
	AbandonSession(context.Context, int64, string) error
	ResetProgress(context.Context, string) error
	SaveVerifiedCompletion(context.Context, db.CompletionRecord) (db.LevelProgress, error)
	GetLeaderboard(context.Context, int, int) ([]db.LeaderboardEntry, error)
	GetLevels(context.Context) ([]engine.LevelDefinition, error)
	GetLevel(context.Context, int) (engine.LevelDefinition, error)
	ArchiveLegacyRecord(context.Context, string, string, string, []byte) error
}

func NewServer(store dataStore, verifier auth.TokenVerifier) *Server {
	return &Server{store: store, verifier: verifier}
}

func (s *Server) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health/live", s.handleLive)
	mux.HandleFunc("GET /api/health/ready", s.handleReady)
	mux.HandleFunc("GET /api/health", s.handleReady)
	mux.HandleFunc("GET /api/levels", s.handleLevels)
	mux.HandleFunc("GET /api/levels/{id}", s.handleLevel)
	mux.HandleFunc("POST /api/validate-solution", s.handleValidateSolution)

	s.protected(mux, "POST /api/players", s.handleUpsertPlayer)
	s.protected(mux, "POST /api/migrations/local-progress", s.handleArchiveLocalProgress)
	s.protected(mux, "GET /api/players/me", s.handleGetPlayer)
	s.protected(mux, "GET /api/progress", s.handleGetProgress)
	s.protected(mux, "GET /api/progress/{levelId}", s.handleGetLevelProgress)
	s.protected(mux, "DELETE /api/progress", s.handleResetProgress)
	s.protected(mux, "POST /api/sessions", s.handleStartSession)
	s.protected(mux, "GET /api/sessions", s.handleGetSessions)
	s.protected(mux, "POST /api/sessions/{sessionID}/move", s.handleSessionMove)
	s.protected(mux, "POST /api/sessions/{sessionID}/undo", s.handleSessionUndo)
	s.protected(mux, "POST /api/sessions/{sessionID}/abandon", s.handleSessionAbandon)
	s.protected(mux, "POST /api/progress/complete", s.handleCompleteLevel)
	mux.HandleFunc("GET /api/leaderboard", s.handleGetLeaderboard)
}

func (s *Server) handleArchiveLocalProgress(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFromContext(r.Context())
	var req struct {
		Key string `json:"key"`
		Raw string `json:"raw"`
	}
	if err := decodeJSON(w, r, &req); err != nil || req.Key != "boxbound_progress_v1" || req.Raw == "" {
		writeError(w, http.StatusBadRequest, "invalid local progress archive payload")
		return
	}
	source, err := json.Marshal(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid local progress archive payload")
		return
	}
	if err := s.store.ArchiveLegacyRecord(r.Context(), "localStorage", identity.UID, req.Key, source); err != nil {
		internalError(w, "archive previous browser progress", err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"archived": true})
}

func (s *Server) protected(mux *http.ServeMux, pattern string, handler http.HandlerFunc) {
	mux.Handle(pattern, auth.RequireIdentity(s.verifier, handler))
}

func (s *Server) handleLive(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) handleLevels(w http.ResponseWriter, r *http.Request) {
	levels, err := s.store.GetLevels(r.Context())
	if err != nil {
		internalError(w, "get levels", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": len(levels), "levels": levels})
}

func (s *Server) handleLevel(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid level id")
		return
	}
	level, err := s.store.GetLevel(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "level not found")
		return
	}
	if err != nil {
		internalError(w, "get level", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"level": level})
}

func (s *Server) handleUpsertPlayer(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFromContext(r.Context())
	var req struct {
		DisplayName string `json:"displayName"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(w, r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON payload")
			return
		}
	}
	name := cleanDisplayName(req.DisplayName)
	if name == "" {
		name = cleanDisplayName(identity.Name)
	}
	if name == "" {
		name = "Keeper"
	}
	player, err := s.store.UpsertPlayer(r.Context(), identity.UID, name)
	if err != nil {
		internalError(w, "upsert player", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"player": player})
}

func (s *Server) handleGetPlayer(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFromContext(r.Context())
	player, err := s.store.GetPlayer(r.Context(), identity.UID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			name := cleanDisplayName(identity.Name)
			if name == "" {
				name = "Keeper"
			}
			player, err = s.store.UpsertPlayer(r.Context(), identity.UID, name)
		}
		if err != nil {
			internalError(w, "get player", err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"player": player})
}

func (s *Server) handleGetProgress(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFromContext(r.Context())
	progress, err := s.store.GetProgress(r.Context(), identity.UID)
	if err != nil {
		internalError(w, "get progress", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"progress": progress})
}

func (s *Server) handleGetLevelProgress(w http.ResponseWriter, r *http.Request) {
	levelID, err := strconv.Atoi(r.PathValue("levelId"))
	if err != nil || levelID < 1 || levelID > len(engine.Levels) {
		writeError(w, http.StatusBadRequest, "invalid level id")
		return
	}
	identity, _ := auth.IdentityFromContext(r.Context())
	progress, err := s.store.GetProgress(r.Context(), identity.UID)
	if err != nil {
		internalError(w, "get level progress", err)
		return
	}
	for _, item := range progress {
		if item.LevelID == levelID {
			writeJSON(w, http.StatusOK, map[string]any{"progress": item})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"progress": map[string]any{
		"levelId": levelID, "unlocked": levelID == 1, "completed": false, "verified": false,
		"bestMoves": nil, "bestPushes": nil, "bestTimeMs": nil, "stars": 0,
	}})
}

func (s *Server) handleResetProgress(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFromContext(r.Context())
	if err := s.store.ResetProgress(r.Context(), identity.UID); err != nil {
		internalError(w, "reset progress", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleStartSession(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFromContext(r.Context())
	var req struct {
		LevelID int `json:"levelId"`
	}
	if err := decodeJSON(w, r, &req); err != nil || req.LevelID < 1 || req.LevelID > len(engine.Levels) {
		writeError(w, http.StatusBadRequest, "valid levelId is required")
		return
	}
	if !s.levelUnlocked(r, identity.UID, req.LevelID) {
		writeError(w, http.StatusForbidden, "level is locked")
		return
	}
	name := cleanDisplayName(identity.Name)
	if name == "" {
		name = "Keeper"
	}
	if _, err := s.store.UpsertPlayer(r.Context(), identity.UID, name); err != nil {
		internalError(w, "ensure player", err)
		return
	}
	sessionID, err := s.store.StartSession(r.Context(), identity.UID, req.LevelID)
	if err != nil {
		internalError(w, "start session", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"sessionId": sessionID,
		"board":     engine.WithDeadlockHints(engine.ParseLevel(engine.Levels[req.LevelID-1])),
		"action":    "idle",
	})
}

func (s *Server) handleGetSessions(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFromContext(r.Context())
	sessions, err := s.store.GetSessions(r.Context(), identity.UID, 50)
	if err != nil {
		internalError(w, "get sessions", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (s *Server) handleSessionMove(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFromContext(r.Context())
	sessionID, err := strconv.ParseInt(r.PathValue("sessionID"), 10, 64)
	if err != nil || sessionID < 1 {
		writeError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	var req struct {
		Direction     engine.Direction `json:"direction"`
		ExpectedMoves int              `json:"expectedMoves"`
	}
	if err := decodeJSON(w, r, &req); err != nil || !validDirection(req.Direction) || req.ExpectedMoves < 0 {
		writeError(w, http.StatusBadRequest, "direction must be U, D, L, or R")
		return
	}
	state, err := s.store.ApplySessionMove(r.Context(), sessionID, identity.UID, req.ExpectedMoves, req.Direction)
	if errors.Is(err, db.ErrSessionUnavailable) {
		writeError(w, http.StatusNotFound, "active session not found")
		return
	}
	if errors.Is(err, db.ErrSessionConflict) {
		writeError(w, http.StatusConflict, "session state changed; reload the chamber")
		return
	}
	if err != nil {
		internalError(w, "apply session move", err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleSessionUndo(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFromContext(r.Context())
	sessionID, err := strconv.ParseInt(r.PathValue("sessionID"), 10, 64)
	if err != nil || sessionID < 1 {
		writeError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	var req struct {
		ExpectedMoves int `json:"expectedMoves"`
	}
	if err := decodeJSON(w, r, &req); err != nil || req.ExpectedMoves < 1 {
		writeError(w, http.StatusBadRequest, "expectedMoves must be a positive move count")
		return
	}
	state, err := s.store.UndoSessionMove(r.Context(), sessionID, identity.UID, req.ExpectedMoves)
	if errors.Is(err, db.ErrSessionUnavailable) {
		writeError(w, http.StatusNotFound, "active session not found")
		return
	}
	if errors.Is(err, db.ErrSessionConflict) {
		writeError(w, http.StatusConflict, "session state changed; reload the chamber")
		return
	}
	if err != nil {
		internalError(w, "undo session move", err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleSessionAbandon(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFromContext(r.Context())
	sessionID, err := strconv.ParseInt(r.PathValue("sessionID"), 10, 64)
	if err != nil || sessionID < 1 {
		writeError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	if err := s.store.AbandonSession(r.Context(), sessionID, identity.UID); errors.Is(err, db.ErrSessionUnavailable) {
		writeError(w, http.StatusNotFound, "active session not found")
		return
	} else if err != nil {
		internalError(w, "abandon session", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleValidateSolution(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LevelID int                `json:"levelId"`
		Moves   []engine.Direction `json:"moves"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	level, ok := engine.GetLevelByID(req.LevelID)
	if !ok {
		writeError(w, http.StatusNotFound, "level not found")
		return
	}
	result := engine.VerifySolutionReplay(level, req.Moves)
	status := http.StatusOK
	if !result.Valid {
		status = http.StatusUnprocessableEntity
	}
	writeJSON(w, status, result)
}

func (s *Server) handleCompleteLevel(w http.ResponseWriter, r *http.Request) {
	identity, _ := auth.IdentityFromContext(r.Context())
	var req struct {
		SessionID int64 `json:"sessionId"`
		LevelID   int   `json:"levelId"`
	}
	if err := decodeJSON(w, r, &req); err != nil || req.SessionID < 1 {
		writeError(w, http.StatusBadRequest, "invalid completion payload")
		return
	}
	level, ok := engine.GetLevelByID(req.LevelID)
	if !ok {
		writeError(w, http.StatusNotFound, "level not found")
		return
	}
	sessionLevelID, status, moves, err := s.store.GetSessionMoves(r.Context(), req.SessionID, identity.UID)
	if errors.Is(err, db.ErrSessionUnavailable) {
		writeError(w, http.StatusNotFound, "active session not found")
		return
	}
	if err != nil {
		internalError(w, "get completion session", err)
		return
	}
	if sessionLevelID != req.LevelID || (status != "in_progress" && status != "completed") {
		writeError(w, http.StatusConflict, "session does not match this level or is closed")
		return
	}
	replay := engine.VerifySolutionReplay(level, moves)
	if !replay.Valid {
		writeJSON(w, http.StatusUnprocessableEntity, replay)
		return
	}
	player, err := s.store.GetPlayer(r.Context(), identity.UID)
	if err != nil {
		internalError(w, "get player", err)
		return
	}
	stars := 1
	if replay.Moves <= level.OptimalMoves {
		stars = 3
	} else if replay.Moves <= int(float64(level.OptimalMoves)*1.35)+2 {
		stars = 2
	}
	saved, err := s.store.SaveVerifiedCompletion(r.Context(), db.CompletionRecord{
		SessionID: req.SessionID, PlayerID: identity.UID, DisplayName: player.DisplayName,
		LevelID: req.LevelID, Moves: replay.Moves, Pushes: replay.Pushes,
		Stars: stars, MoveSequence: moves,
	})
	if err != nil {
		if errors.Is(err, db.ErrSessionUnavailable) {
			writeError(w, http.StatusForbidden, "session does not belong to this player or is not active")
			return
		}
		internalError(w, "save verified completion", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"verified": true, "persisted": true, "progress": saved, "replay": replay,
		"elapsedMs": saved.BestTimeMs, "stars": stars,
	})
}

func (s *Server) handleGetLeaderboard(w http.ResponseWriter, r *http.Request) {
	levelID, err := strconv.Atoi(r.URL.Query().Get("levelId"))
	if err != nil || levelID < 1 || levelID > len(engine.Levels) {
		writeError(w, http.StatusBadRequest, "valid levelId query parameter is required")
		return
	}
	limit := 25
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			writeError(w, http.StatusBadRequest, "limit must be between 1 and 100")
			return
		}
		limit = parsed
	}
	entries, err := s.store.GetLeaderboard(r.Context(), levelID, limit)
	if err != nil {
		internalError(w, "get leaderboard", err)
		return
	}
	items := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		items = append(items, map[string]any{
			"id":       fmt.Sprintf("%d_%s", entry.LevelID, entry.PlayerID),
			"playerId": entry.PlayerID, "username": entry.DisplayName,
			"levelId": entry.LevelID, "bestMoves": entry.BestMoves,
			"bestPushes": entry.BestPushes, "bestTimeMs": entry.BestTimeMs,
			"updatedAt": entry.UpdatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"levelId": levelID, "entries": items})
}

func (s *Server) levelUnlocked(r *http.Request, playerID string, levelID int) bool {
	if levelID == 1 {
		return true
	}
	progress, err := s.store.GetProgress(r.Context(), playerID)
	if err != nil {
		return false
	}
	completed := make(map[int]bool, len(progress))
	for _, item := range progress {
		completed[item.LevelID] = item.Completed
	}
	for id := 1; id < levelID; id++ {
		if !completed[id] {
			return false
		}
	}
	return true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dest any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dest); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("request contains multiple JSON values")
	}
	return nil
}

func cleanDisplayName(value string) string {
	value = strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
	if len([]rune(value)) > 32 {
		value = string([]rune(value)[:32])
	}
	return value
}

func validDirection(direction engine.Direction) bool {
	return direction == engine.DirUp || direction == engine.DirDown || direction == engine.DirLeft || direction == engine.DirRight
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		slog.Error("encode response", "error", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func internalError(w http.ResponseWriter, operation string, err error) {
	slog.Error(operation, "error", err)
	writeError(w, http.StatusInternalServerError, "internal server error")
}
