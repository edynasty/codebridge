package v14

import _ "embed"

// SQL is the runtime schema v14 migration.
//
//go:embed schema.sql
var SQL string
