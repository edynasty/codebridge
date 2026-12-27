package v16

import _ "embed"

// SQL is the runtime schema v16 migration.
//
//go:embed schema.sql
var SQL string
