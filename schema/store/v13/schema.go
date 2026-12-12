package v13

import _ "embed"

// SQL is the runtime schema v13 migration.
//
//go:embed schema.sql
var SQL string
