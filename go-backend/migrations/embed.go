package migrations

import _ "embed"

type Migration struct {
	Version int
	SQL     string
}

//go:embed 001_init.sql
var initSQL string

//go:embed 002_indexes.sql
var indexesSQL string

//go:embed 003_level_hints.sql
var hintsSQL string

//go:embed 004_legacy_import.sql
var legacyImportSQL string

var All = []Migration{
	{Version: 1, SQL: initSQL},
	{Version: 2, SQL: indexesSQL},
	{Version: 3, SQL: hintsSQL},
	{Version: 4, SQL: legacyImportSQL},
}
