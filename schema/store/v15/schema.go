package v15

import _ "embed"

// SQL is the runtime schema v15 migration.
//
//go:embed schema.sql
var SQL string
