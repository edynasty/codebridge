// Package storev6 embeds the forward-only durable Run schema extension.
package storev6

import _ "embed"

const Version = 6

//go:embed schema.sql
var schema string

func SQL() string { return schema }
