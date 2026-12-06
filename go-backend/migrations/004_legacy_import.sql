ALTER TABLE player_progress
    ADD COLUMN IF NOT EXISTS verified BOOLEAN NOT NULL DEFAULT TRUE;

CREATE TABLE IF NOT EXISTS legacy_import_records (
    collection_name TEXT NOT NULL,
    player_id TEXT NOT NULL,
    record_id TEXT NOT NULL,
    source_document JSONB NOT NULL,
    imported_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (collection_name, player_id, record_id)
);

CREATE INDEX IF NOT EXISTS idx_legacy_import_player
    ON legacy_import_records (player_id, collection_name);
