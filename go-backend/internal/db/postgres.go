package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/darrstudios/boxbound/internal/engine"
	"github.com/darrstudios/boxbound/migrations"
	_ "github.com/lib/pq"
)

type Store struct {
	db *sql.DB
}

var ErrNotFound = sql.ErrNoRows

type Player struct {
	ID          string    `json:"id"`
	DisplayName string    `json:"displayName"`
	CreatedAt   time.Time `json:"createdAt"`
}

type LevelProgress struct {
	PlayerID   string    `json:"playerId"`
	LevelID    int       `json:"levelId"`
	Unlocked   bool      `json:"unlocked"`
	Completed  bool      `json:"completed"`
	Verified   bool      `json:"verified"`
	BestMoves  *int      `json:"bestMoves,omitempty"`
	BestPushes *int      `json:"bestPushes,omitempty"`
	BestTimeMs *int64    `json:"bestTimeMs,omitempty"`
	Stars      int       `json:"stars"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type LeaderboardEntry struct {
	PlayerID    string    `json:"playerId"`
	DisplayName string    `json:"displayName"`
	LevelID     int       `json:"levelId"`
	BestMoves   int       `json:"bestMoves"`
	BestPushes  int       `json:"bestPushes"`
	BestTimeMs  int64     `json:"bestTimeMs"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type GameSession struct {
	ID          int64      `json:"id"`
	PlayerID    string     `json:"playerId"`
	LevelID     int        `json:"levelId"`
	Status      string     `json:"status"`
	Moves       int        `json:"moves"`
	Pushes      int        `json:"pushes"`
	ElapsedMs   int64      `json:"elapsedMs"`
	StartedAt   time.Time  `json:"startedAt"`
	CompletedAt *time.Time `json:"completedAt,omitempty"`
}

type SessionState struct {
	Board          engine.BoardState `json:"board"`
	Action         string            `json:"action"`
	ReachedTarget  bool              `json:"reachedTarget"`
	PushedBoxIndex int               `json:"pushedBoxIndex"`
}

var ErrSessionUnavailable = errors.New("session unavailable")
var ErrSessionConflict = errors.New("session state changed")

type CompletionRecord struct {
	SessionID    int64
	PlayerID     string
	DisplayName  string
	LevelID      int
	Moves        int
	Pushes       int
	ElapsedMs    int64
	Stars        int
	MoveSequence []engine.Direction
}

func Open(ctx context.Context, dsn string) (*Store, error) {
	conn, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("open postgres connection: %w", err)
	}
	conn.SetMaxOpenConns(16)
	conn.SetMaxIdleConns(4)
	conn.SetConnMaxLifetime(30 * time.Minute)

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := conn.PingContext(pingCtx); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	return &Store{db: conn}, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	)`); err != nil {
		return fmt.Errorf("create migration table: %w", err)
	}
	for _, migration := range migrations.All {
		var exists bool
		if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, migration.Version).Scan(&exists); err != nil {
			return fmt.Errorf("check migration %d: %w", migration.Version, err)
		}
		if exists {
			continue
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", migration.Version, err)
		}
		if _, err = tx.ExecContext(ctx, migration.SQL); err == nil {
			_, err = tx.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, migration.Version)
		}
		if err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply migration %d: %w", migration.Version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", migration.Version, err)
		}
	}
	return nil
}

func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

func (s *Store) SeedLevels(ctx context.Context, levels []engine.LevelDefinition) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin seed levels tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO levels (
			id, name, difficulty, theme, hint, optimal_moves,
			difficulty_scale, is_difficulty_step, box_count, layout_json
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name,
			difficulty = EXCLUDED.difficulty,
			theme = EXCLUDED.theme,
			hint = EXCLUDED.hint,
			optimal_moves = EXCLUDED.optimal_moves,
			difficulty_scale = EXCLUDED.difficulty_scale,
			is_difficulty_step = EXCLUDED.is_difficulty_step,
			box_count = EXCLUDED.box_count,
			layout_json = EXCLUDED.layout_json
	`)
	if err != nil {
		return fmt.Errorf("prepare seed levels stmt: %w", err)
	}
	defer stmt.Close()

	for _, lvl := range levels {
		parsed := engine.ParseLevel(lvl)
		layoutJSON, err := json.Marshal(lvl.Layout)
		if err != nil {
			return fmt.Errorf("marshal layout for level %d: %w", lvl.ID, err)
		}
		if _, err := stmt.ExecContext(
			ctx,
			lvl.ID,
			lvl.Name,
			lvl.Difficulty,
			lvl.Theme,
			lvl.Hint,
			lvl.OptimalMoves,
			lvl.DifficultyScale,
			lvl.IsDifficultyStep,
			len(parsed.Boxes),
			string(layoutJSON),
		); err != nil {
			return fmt.Errorf("upsert level %d: %w", lvl.ID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit seed levels tx: %w", err)
	}
	return nil
}

func (s *Store) GetLevels(ctx context.Context) ([]engine.LevelDefinition, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, difficulty, theme, hint, optimal_moves,
		       difficulty_scale, is_difficulty_step, layout_json
		FROM levels ORDER BY id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("query levels: %w", err)
	}
	defer rows.Close()
	levels := make([]engine.LevelDefinition, 0)
	for rows.Next() {
		level, err := scanLevel(rows)
		if err != nil {
			return nil, err
		}
		levels = append(levels, level)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate levels: %w", err)
	}
	return levels, nil
}

func (s *Store) GetLevel(ctx context.Context, id int) (engine.LevelDefinition, error) {
	level, err := scanLevel(s.db.QueryRowContext(ctx, `
		SELECT id, name, difficulty, theme, hint, optimal_moves,
		       difficulty_scale, is_difficulty_step, layout_json
		FROM levels WHERE id = $1
	`, id))
	if err != nil {
		return engine.LevelDefinition{}, fmt.Errorf("get level: %w", err)
	}
	return level, nil
}

type rowScanner interface {
	Scan(...any) error
}

func scanLevel(row rowScanner) (engine.LevelDefinition, error) {
	var level engine.LevelDefinition
	var layoutJSON []byte
	if err := row.Scan(&level.ID, &level.Name, &level.Difficulty, &level.Theme, &level.Hint,
		&level.OptimalMoves, &level.DifficultyScale, &level.IsDifficultyStep, &layoutJSON); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return engine.LevelDefinition{}, ErrNotFound
		}
		return engine.LevelDefinition{}, fmt.Errorf("scan level: %w", err)
	}
	if err := json.Unmarshal(layoutJSON, &level.Layout); err != nil {
		return engine.LevelDefinition{}, fmt.Errorf("decode level layout: %w", err)
	}
	return level, nil
}

func (s *Store) UpsertPlayer(ctx context.Context, id, displayName string) (Player, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Player{}, fmt.Errorf("begin player upsert: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var p Player
	err = tx.QueryRowContext(ctx, `
		INSERT INTO players (id, display_name)
		VALUES ($1, $2)
		ON CONFLICT (id) DO UPDATE SET display_name = EXCLUDED.display_name
		RETURNING id, display_name, created_at
	`, id, displayName).Scan(&p.ID, &p.DisplayName, &p.CreatedAt)
	if err != nil {
		return Player{}, fmt.Errorf("upsert player: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE leaderboard SET display_name = $2 WHERE player_id = $1`, id, displayName); err != nil {
		return Player{}, fmt.Errorf("update leaderboard display name: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Player{}, fmt.Errorf("commit player upsert: %w", err)
	}
	return p, nil
}

func (s *Store) GetPlayer(ctx context.Context, id string) (Player, error) {
	var player Player
	err := s.db.QueryRowContext(ctx, `SELECT id, display_name, created_at FROM players WHERE id = $1`, id).
		Scan(&player.ID, &player.DisplayName, &player.CreatedAt)
	if err != nil {
		return Player{}, fmt.Errorf("get player: %w", err)
	}
	return player, nil
}

func (s *Store) GetProgress(ctx context.Context, playerID string) ([]LevelProgress, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT player_id, level_id, unlocked, completed, verified,
		       best_moves, best_pushes, best_time_ms, stars, updated_at
		FROM player_progress
		WHERE player_id = $1
		ORDER BY level_id ASC
	`, playerID)
	if err != nil {
		return nil, fmt.Errorf("query player progress: %w", err)
	}
	defer rows.Close()

	items := make([]LevelProgress, 0)
	for rows.Next() {
		var item LevelProgress
		var bestMoves sql.NullInt64
		var bestPushes sql.NullInt64
		var bestTime sql.NullInt64

		if err := rows.Scan(
			&item.PlayerID,
			&item.LevelID,
			&item.Unlocked,
			&item.Completed,
			&item.Verified,
			&bestMoves,
			&bestPushes,
			&bestTime,
			&item.Stars,
			&item.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan player progress: %w", err)
		}
		if bestMoves.Valid {
			v := int(bestMoves.Int64)
			item.BestMoves = &v
		}
		if bestPushes.Valid {
			v := int(bestPushes.Int64)
			item.BestPushes = &v
		}
		if bestTime.Valid {
			v := bestTime.Int64
			item.BestTimeMs = &v
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate player progress: %w", err)
	}
	return items, nil
}

func (s *Store) StartSession(ctx context.Context, playerID string, levelID int) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin game session: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		UPDATE game_sessions SET status = 'restarted'
		WHERE player_id = $1 AND status = 'in_progress'
	`, playerID); err != nil {
		return 0, fmt.Errorf("close previous active sessions: %w", err)
	}
	var sessionID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO game_sessions (player_id, level_id, status)
		VALUES ($1, $2, 'in_progress')
		RETURNING id
	`, playerID, levelID).Scan(&sessionID)
	if err != nil {
		return 0, fmt.Errorf("start game session: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit game session: %w", err)
	}
	return sessionID, nil
}

func (s *Store) ApplySessionMove(ctx context.Context, sessionID int64, playerID string, expectedMoves int, direction engine.Direction) (SessionState, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SessionState{}, fmt.Errorf("begin session move: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	levelID, status, facing, moves, err := loadSessionState(ctx, tx, sessionID, playerID)
	if err != nil {
		return SessionState{}, err
	}
	if status != "in_progress" {
		return SessionState{}, ErrSessionUnavailable
	}
	level, ok := engine.GetLevelByID(levelID)
	if !ok {
		return SessionState{}, fmt.Errorf("session references unknown level %d", levelID)
	}
	board, err := replaySession(level, moves, facing)
	if err != nil {
		return SessionState{}, err
	}
	if board.Moves > expectedMoves {
		if err := tx.Commit(); err != nil {
			return SessionState{}, fmt.Errorf("finish duplicate session move: %w", err)
		}
		return SessionState{Board: board, Action: "idle", PushedBoxIndex: -1}, nil
	}
	if board.Moves != expectedMoves || board.Completed {
		return SessionState{}, ErrSessionConflict
	}
	previousMoves, previousPushes := board.Moves, board.Pushes
	board = engine.ApplyMove(board, direction)
	action := "bump"
	reachedTarget := false
	pushedBoxIndex := -1
	if board.Moves > previousMoves {
		moves = append(moves, direction)
		if board.Pushes > previousPushes {
			action = "push"
			pushedBoxIndex = board.History[len(board.History)-1].PushedBoxIndex
			box := board.Boxes[pushedBoxIndex]
			reachedTarget = board.Tiles[box.Y][box.X] == engine.TileTarget
		} else {
			action = "move"
		}
	}
	sequenceJSON, err := json.Marshal(moves)
	if err != nil {
		return SessionState{}, fmt.Errorf("marshal session moves: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE game_sessions SET moves_count = $3, pushes_count = $4,
			move_sequence = $5::jsonb, facing = $6
		WHERE id = $1 AND player_id = $2 AND status = 'in_progress'
	`, sessionID, playerID, board.Moves, board.Pushes, string(sequenceJSON), direction); err != nil {
		return SessionState{}, fmt.Errorf("save session move: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return SessionState{}, fmt.Errorf("commit session move: %w", err)
	}
	return SessionState{Board: engine.WithDeadlockHints(board), Action: action, ReachedTarget: reachedTarget, PushedBoxIndex: pushedBoxIndex}, nil
}

func (s *Store) UndoSessionMove(ctx context.Context, sessionID int64, playerID string, expectedMoves int) (SessionState, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SessionState{}, fmt.Errorf("begin session undo: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	levelID, status, facing, moves, err := loadSessionState(ctx, tx, sessionID, playerID)
	if err != nil {
		return SessionState{}, err
	}
	if status != "in_progress" {
		return SessionState{}, ErrSessionUnavailable
	}
	level, ok := engine.GetLevelByID(levelID)
	if !ok {
		return SessionState{}, fmt.Errorf("session references unknown level %d", levelID)
	}
	currentBoard, err := replaySession(level, moves, facing)
	if err != nil {
		return SessionState{}, err
	}
	if currentBoard.Moves < expectedMoves {
		if err := tx.Commit(); err != nil {
			return SessionState{}, fmt.Errorf("finish duplicate session undo: %w", err)
		}
		return SessionState{Board: currentBoard, Action: "undo", PushedBoxIndex: -1}, nil
	}
	if currentBoard.Moves != expectedMoves {
		return SessionState{}, ErrSessionConflict
	}
	if len(moves) > 0 {
		moves = moves[:len(moves)-1]
	}
	board, err := replaySession(level, moves, "")
	if err != nil {
		return SessionState{}, err
	}
	sequenceJSON, err := json.Marshal(moves)
	if err != nil {
		return SessionState{}, fmt.Errorf("marshal session moves: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE game_sessions SET moves_count = $3, pushes_count = $4,
			move_sequence = $5::jsonb, facing = $6
		WHERE id = $1 AND player_id = $2 AND status = 'in_progress'
	`, sessionID, playerID, board.Moves, board.Pushes, string(sequenceJSON), board.Facing); err != nil {
		return SessionState{}, fmt.Errorf("save session undo: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return SessionState{}, fmt.Errorf("commit session undo: %w", err)
	}
	return SessionState{Board: engine.WithDeadlockHints(board), Action: "undo", PushedBoxIndex: -1}, nil
}

func (s *Store) GetSessionMoves(ctx context.Context, sessionID int64, playerID string) (int, string, []engine.Direction, error) {
	var levelID int
	var status string
	var rawMoves []byte
	err := s.db.QueryRowContext(ctx, `
		SELECT level_id, status, move_sequence FROM game_sessions WHERE id = $1 AND player_id = $2
	`, sessionID, playerID).Scan(&levelID, &status, &rawMoves)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, "", nil, ErrSessionUnavailable
		}
		return 0, "", nil, fmt.Errorf("get session moves: %w", err)
	}
	var moves []engine.Direction
	if err := json.Unmarshal(rawMoves, &moves); err != nil {
		return 0, "", nil, fmt.Errorf("decode stored session moves: %w", err)
	}
	return levelID, status, moves, nil
}

func (s *Store) AbandonSession(ctx context.Context, sessionID int64, playerID string) error {
	result, err := s.db.ExecContext(ctx, `
		UPDATE game_sessions SET status = 'restarted'
		WHERE id = $1 AND player_id = $2 AND status = 'in_progress'
	`, sessionID, playerID)
	if err != nil {
		return fmt.Errorf("abandon game session: %w", err)
	}
	if count, err := result.RowsAffected(); err == nil && count == 0 {
		return ErrSessionUnavailable
	}
	return nil
}

func loadSessionState(ctx context.Context, tx *sql.Tx, sessionID int64, playerID string) (int, string, engine.Direction, []engine.Direction, error) {
	var levelID int
	var status string
	var facing string
	var rawMoves []byte
	err := tx.QueryRowContext(ctx, `
		SELECT level_id, status, facing, move_sequence FROM game_sessions
		WHERE id = $1 AND player_id = $2 FOR UPDATE
	`, sessionID, playerID).Scan(&levelID, &status, &facing, &rawMoves)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, "", "", nil, ErrSessionUnavailable
		}
		return 0, "", "", nil, fmt.Errorf("load session: %w", err)
	}
	var moves []engine.Direction
	if err := json.Unmarshal(rawMoves, &moves); err != nil {
		return 0, "", "", nil, fmt.Errorf("decode stored session moves: %w", err)
	}
	return levelID, status, engine.Direction(facing), moves, nil
}

func replaySession(level engine.LevelDefinition, moves []engine.Direction, facing engine.Direction) (engine.BoardState, error) {
	board := engine.ParseLevel(level)
	for _, direction := range moves {
		before := board.Moves
		board = engine.ApplyMove(board, direction)
		if board.Moves != before+1 {
			return engine.BoardState{}, fmt.Errorf("stored session contains an invalid move")
		}
	}
	if facing == engine.DirUp || facing == engine.DirDown || facing == engine.DirLeft || facing == engine.DirRight {
		board.Facing = facing
	}
	return engine.WithDeadlockHints(board), nil
}

func (s *Store) GetSessions(ctx context.Context, playerID string, limit int) ([]GameSession, error) {
	if limit < 1 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, player_id, level_id, status, moves_count, pushes_count,
		       elapsed_ms, started_at, completed_at
		FROM game_sessions WHERE player_id = $1
		ORDER BY started_at DESC LIMIT $2
	`, playerID, limit)
	if err != nil {
		return nil, fmt.Errorf("query player sessions: %w", err)
	}
	defer rows.Close()
	sessions := make([]GameSession, 0)
	for rows.Next() {
		var item GameSession
		var completedAt sql.NullTime
		if err := rows.Scan(&item.ID, &item.PlayerID, &item.LevelID, &item.Status, &item.Moves,
			&item.Pushes, &item.ElapsedMs, &item.StartedAt, &completedAt); err != nil {
			return nil, fmt.Errorf("scan player session: %w", err)
		}
		if completedAt.Valid {
			item.CompletedAt = &completedAt.Time
		}
		sessions = append(sessions, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate player sessions: %w", err)
	}
	return sessions, nil
}

func (s *Store) ResetProgress(ctx context.Context, playerID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin progress reset: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM player_progress WHERE player_id = $1`, playerID); err != nil {
		return fmt.Errorf("delete player progress: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM leaderboard WHERE player_id = $1`, playerID); err != nil {
		return fmt.Errorf("delete player leaderboard entries: %w", err)
	}
	return tx.Commit()
}

func (s *Store) ArchiveLegacyRecord(ctx context.Context, collection, playerID, recordID string, source []byte) error {
	if collection == "" || playerID == "" || recordID == "" || !json.Valid(source) {
		return fmt.Errorf("invalid legacy record")
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO legacy_import_records (collection_name, player_id, record_id, source_document)
		VALUES ($1, $2, $3, $4::jsonb)
		ON CONFLICT (collection_name, player_id, record_id) DO UPDATE SET source_document = EXCLUDED.source_document
	`, collection, playerID, recordID, string(source))
	if err != nil {
		return fmt.Errorf("archive legacy record: %w", err)
	}
	return nil
}

func (s *Store) ImportVerifiedProgress(ctx context.Context, playerID string, levelID, moves, pushes int) error {
	if playerID == "" || levelID < 1 || levelID > len(engine.Levels) || moves < 1 || pushes < 0 {
		return fmt.Errorf("invalid verified legacy progress")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin legacy progress import: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO player_progress (
			player_id, level_id, unlocked, completed, verified,
			best_moves, best_pushes, best_time_ms, stars, updated_at
		) VALUES ($1, $2, TRUE, TRUE, TRUE, $3, $4, NULL, 1, NOW())
		ON CONFLICT (player_id, level_id) DO UPDATE SET
			completed = TRUE, verified = TRUE,
			best_moves = CASE WHEN player_progress.best_moves IS NULL THEN EXCLUDED.best_moves
				ELSE LEAST(player_progress.best_moves, EXCLUDED.best_moves) END,
			best_pushes = CASE WHEN player_progress.best_moves IS NULL OR EXCLUDED.best_moves < player_progress.best_moves
				THEN EXCLUDED.best_pushes ELSE player_progress.best_pushes END,
			stars = GREATEST(player_progress.stars, EXCLUDED.stars), updated_at = NOW()
	`, playerID, levelID, moves, pushes); err != nil {
		return fmt.Errorf("import verified progress: %w", err)
	}
	if levelID < len(engine.Levels) {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO player_progress (player_id, level_id, unlocked, completed, verified, stars)
			VALUES ($1, $2, TRUE, FALSE, TRUE, 0)
			ON CONFLICT (player_id, level_id) DO UPDATE SET unlocked = TRUE
		`, playerID, levelID+1); err != nil {
			return fmt.Errorf("unlock imported next level: %w", err)
		}
	}
	return tx.Commit()
}

func (s *Store) SaveVerifiedCompletion(ctx context.Context, rec CompletionRecord) (LevelProgress, error) {
	if rec.SessionID <= 0 || rec.PlayerID == "" || rec.Moves <= 0 || rec.ElapsedMs < 0 {
		return LevelProgress{}, fmt.Errorf("invalid completion record")
	}
	movesJSON, err := json.Marshal(rec.MoveSequence)
	if err != nil {
		return LevelProgress{}, fmt.Errorf("marshal move sequence: %w", err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return LevelProgress{}, fmt.Errorf("begin completion tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO players (id, display_name)
		VALUES ($1, $2)
		ON CONFLICT (id) DO UPDATE SET display_name = EXCLUDED.display_name
	`, rec.PlayerID, rec.DisplayName); err != nil {
		return LevelProgress{}, fmt.Errorf("ensure player exists: %w", err)
	}
	var existingStatus string
	var existingMoves []byte
	var existingElapsedMs int64
	err = tx.QueryRowContext(ctx, `
		SELECT status, move_sequence, elapsed_ms FROM game_sessions
		WHERE id = $1 AND player_id = $2 AND level_id = $3 FOR UPDATE
	`, rec.SessionID, rec.PlayerID, rec.LevelID).Scan(&existingStatus, &existingMoves, &existingElapsedMs)
	if err != nil || string(existingMoves) != string(movesJSON) || (existingStatus != "in_progress" && existingStatus != "completed") {
		return LevelProgress{}, ErrSessionUnavailable
	}
	if existingStatus == "in_progress" {
		if err := tx.QueryRowContext(ctx, `
			UPDATE game_sessions SET status = 'completed', moves_count = $2,
				pushes_count = $3,
				elapsed_ms = GREATEST(100, (EXTRACT(EPOCH FROM (NOW() - started_at)) * 1000)::BIGINT),
				completed_at = NOW()
			WHERE id = $1 AND player_id = $4 AND level_id = $5
			RETURNING elapsed_ms
		`, rec.SessionID, rec.Moves, rec.Pushes, rec.PlayerID, rec.LevelID).Scan(&rec.ElapsedMs); err != nil {
			return LevelProgress{}, fmt.Errorf("complete owned game session: %w", err)
		}
	} else {
		rec.ElapsedMs = existingElapsedMs
	}

	var prog LevelProgress
	var bestMoves sql.NullInt64
	var bestPushes sql.NullInt64
	var bestTime sql.NullInt64

	err = tx.QueryRowContext(ctx, `
		INSERT INTO player_progress (
			player_id, level_id, unlocked, completed,
			best_moves, best_pushes, best_time_ms, stars, updated_at
		) VALUES ($1, $2, TRUE, TRUE, $3, $4, $5, $6, NOW())
		ON CONFLICT (player_id, level_id) DO UPDATE SET
			unlocked = TRUE,
			completed = TRUE,
			verified = TRUE,
			best_moves = CASE
				WHEN player_progress.best_moves IS NULL OR EXCLUDED.best_moves < player_progress.best_moves
				THEN EXCLUDED.best_moves ELSE player_progress.best_moves
			END,
			best_pushes = CASE
				WHEN player_progress.best_moves IS NULL OR EXCLUDED.best_moves < player_progress.best_moves
				THEN EXCLUDED.best_pushes ELSE player_progress.best_pushes
			END,
			best_time_ms = CASE
				WHEN player_progress.best_time_ms IS NULL OR EXCLUDED.best_time_ms < player_progress.best_time_ms
				THEN EXCLUDED.best_time_ms ELSE player_progress.best_time_ms
			END,
			stars = GREATEST(player_progress.stars, EXCLUDED.stars),
			updated_at = NOW()
		RETURNING player_id, level_id, unlocked, completed,
		          verified, best_moves, best_pushes, best_time_ms, stars, updated_at
	`, rec.PlayerID, rec.LevelID, rec.Moves, rec.Pushes, rec.ElapsedMs, rec.Stars).Scan(
		&prog.PlayerID,
		&prog.LevelID,
		&prog.Unlocked,
		&prog.Completed,
		&prog.Verified,
		&bestMoves,
		&bestPushes,
		&bestTime,
		&prog.Stars,
		&prog.UpdatedAt,
	)
	if err != nil {
		return LevelProgress{}, fmt.Errorf("upsert player progress: %w", err)
	}
	if bestMoves.Valid {
		v := int(bestMoves.Int64)
		prog.BestMoves = &v
	}
	if bestPushes.Valid {
		v := int(bestPushes.Int64)
		prog.BestPushes = &v
	}
	if bestTime.Valid {
		v := bestTime.Int64
		prog.BestTimeMs = &v
	}

	if rec.LevelID < len(engine.Levels) {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO player_progress (player_id, level_id, unlocked, completed, stars, updated_at)
			VALUES ($1, $2, TRUE, FALSE, 0, NOW())
			ON CONFLICT (player_id, level_id) DO UPDATE SET unlocked = TRUE
		`, rec.PlayerID, rec.LevelID+1); err != nil {
			return LevelProgress{}, fmt.Errorf("unlock next level: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO leaderboard (
			player_id, display_name, level_id, best_moves,
			best_pushes, best_time_ms, verified_moves, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, NOW())
		ON CONFLICT (player_id, level_id) DO UPDATE SET
			display_name = EXCLUDED.display_name,
			best_moves = CASE
				WHEN EXCLUDED.best_moves < leaderboard.best_moves
				  OR (EXCLUDED.best_moves = leaderboard.best_moves AND EXCLUDED.best_time_ms < leaderboard.best_time_ms)
				THEN EXCLUDED.best_moves ELSE leaderboard.best_moves
			END,
			best_pushes = CASE
				WHEN EXCLUDED.best_moves < leaderboard.best_moves
				  OR (EXCLUDED.best_moves = leaderboard.best_moves AND EXCLUDED.best_time_ms < leaderboard.best_time_ms)
				THEN EXCLUDED.best_pushes ELSE leaderboard.best_pushes
			END,
			best_time_ms = CASE
				WHEN EXCLUDED.best_moves < leaderboard.best_moves
				  OR (EXCLUDED.best_moves = leaderboard.best_moves AND EXCLUDED.best_time_ms < leaderboard.best_time_ms)
				THEN EXCLUDED.best_time_ms ELSE leaderboard.best_time_ms
			END,
			verified_moves = CASE
				WHEN EXCLUDED.best_moves < leaderboard.best_moves
				  OR (EXCLUDED.best_moves = leaderboard.best_moves AND EXCLUDED.best_time_ms < leaderboard.best_time_ms)
				THEN EXCLUDED.verified_moves ELSE leaderboard.verified_moves
			END,
			updated_at = NOW()
	`, rec.PlayerID, rec.DisplayName, rec.LevelID, rec.Moves, rec.Pushes, rec.ElapsedMs, string(movesJSON)); err != nil {
		return LevelProgress{}, fmt.Errorf("upsert leaderboard entry: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return LevelProgress{}, fmt.Errorf("commit completion tx: %w", err)
	}
	return prog, nil
}

func (s *Store) GetLeaderboard(ctx context.Context, levelID int, limit int) ([]LeaderboardEntry, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT player_id, display_name, level_id, best_moves,
		       best_pushes, best_time_ms, updated_at
		FROM leaderboard
		WHERE level_id = $1
		ORDER BY best_moves ASC, best_time_ms ASC, updated_at ASC
		LIMIT $2
	`, levelID, limit)
	if err != nil {
		return nil, fmt.Errorf("query leaderboard: %w", err)
	}
	defer rows.Close()

	entries := make([]LeaderboardEntry, 0)
	for rows.Next() {
		var e LeaderboardEntry
		if err := rows.Scan(
			&e.PlayerID,
			&e.DisplayName,
			&e.LevelID,
			&e.BestMoves,
			&e.BestPushes,
			&e.BestTimeMs,
			&e.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan leaderboard entry: %w", err)
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate leaderboard: %w", err)
	}
	return entries, nil
}
