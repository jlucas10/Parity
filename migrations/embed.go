// Package migrations holds the SQL files that build the database. They are
// compiled into the program, so a service can set up its own database
// without needing the files on disk.
package migrations

import "embed"

// FS contains every .sql file in this folder.
//
//go:embed *.sql
var FS embed.FS
