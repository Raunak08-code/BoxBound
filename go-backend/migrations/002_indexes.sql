CREATE INDEX IF NOT EXISTS idx_progress_player_level
    ON player_progress (player_id, level_id);

CREATE INDEX IF NOT EXISTS idx_sessions_player_started
    ON game_sessions (player_id, started_at DESC);

CREATE INDEX IF NOT EXISTS idx_leaderboard_level_rank
    ON leaderboard (level_id, best_moves ASC, best_time_ms ASC, updated_at ASC);

ALTER TABLE game_sessions
    ADD COLUMN IF NOT EXISTS facing TEXT NOT NULL DEFAULT 'D';
