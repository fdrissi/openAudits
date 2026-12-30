// Package migrations holds the database changes, in order, as SQL files inside the program.
package migrations

import "embed"

//go:embed *.sql
var Files embed.FS
