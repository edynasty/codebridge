// Package storev8 embeds the forward-only native Bash trust schema extension.
package storev8

import _ "embed"

const Version = 8

//go:embed schema.sql
var schema string

func SQL() string { return schema }
