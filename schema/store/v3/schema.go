// Package storev3 carries the CodeBridge runtime store schema v3 as a
// language-neutral artifact (schema.sql) plus the Go binding the daemon embeds.
//
// schema.sql is authoritative for the version it describes: the file and the
// Version constant change together, and internal/runtime applies the DDL inside
// one forward-only migration transaction on top of v2. Go and Swift consumers
// read the same file, so no binding is generated from Go structs
// (docs/v2/provider-contracts.md §7).
package storev3

import _ "embed"

// Version is the store schema version described by schema.sql.
const Version = 3

//go:embed schema.sql
var schema string

// SQL returns the schema v3 DDL.
func SQL() string { return schema }
