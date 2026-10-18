// Package storev7 embeds the forward-only Native Files trust schema extension.
package storev7

import _ "embed"

const Version = 7

//go:embed schema.sql
var schema string

func SQL() string { return schema }
