package infra

// Driver registration for the process binary. Business packages never import a
// driver; this file is the one place where the link happens.
import (
	_ "github.com/jackc/pgx/v5/stdlib" // registers "pgx"
	_ "modernc.org/sqlite"             // registers "sqlite" (pure Go, no cgo)
)
