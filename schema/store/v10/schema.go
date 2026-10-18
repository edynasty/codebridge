package v10

import _ "embed"

// SQL is the runtime schema v10 migration.
//
//go:embed schema.sql
var SQL string
