package v11

import _ "embed"

// SQL is the runtime schema v11 migration.
//
//go:embed schema.sql
var SQL string
