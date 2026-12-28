// Package migrations embeds the SQL files that set up punkd's PostgreSQL schema.
package migrations

import "embed"

// FS embeds all SQL migration files in this directory.
//
//go:embed *.sql
var FS embed.FS
