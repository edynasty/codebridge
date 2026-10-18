// Package storev9 embeds the forward-only Project lifecycle schema extension.
package storev9

import _ "embed"

const Version = 9

//go:embed schema.sql
var schema string

func SQL() string { return schema }
