// Package migrations embeds the SQL migrations, for the server's migrate mode.
package migrations

import "embed"

// FS holds every migration, at its root.
//
//go:embed *.sql
var FS embed.FS
