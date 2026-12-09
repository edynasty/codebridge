package v12

import _ "embed"

// SQL is the runtime schema v12 migration.
//
//go:embed schema.sql
var SQL string
