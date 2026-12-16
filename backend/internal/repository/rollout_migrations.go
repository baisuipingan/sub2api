package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"strings"
)

// The rollout roles may share a database only with the same migration set.
// Never apply, repair or initialize migrations while a peer serves requests.
func verifyRolloutMigrations(ctx context.Context, db *sql.DB, files fs.FS) error {
	names, err := fs.Glob(files, "*.sql")
	if err != nil {
		return err
	}
	expected := make(map[string]string, len(names))
	for _, name := range names {
		b, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		if content := strings.TrimSpace(string(b)); content != "" {
			sum := sha256.Sum256([]byte(content))
			expected[name] = hex.EncodeToString(sum[:])
		}
	}
	if len(expected) == 0 {
		return fmt.Errorf("empty rollout migration manifest")
	}
	rows, err := db.QueryContext(ctx, "SELECT filename, checksum FROM schema_migrations")
	if err != nil {
		return fmt.Errorf("read rollout migrations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name, actual string
		if err := rows.Scan(&name, &actual); err != nil {
			return err
		}
		want, ok := expected[name]
		if !ok {
			return fmt.Errorf("unexpected rollout migration: %s", name)
		}
		if want != actual && !isMigrationChecksumCompatible(name, actual, want) {
			return fmt.Errorf("rollout migration checksum differs: %s", name)
		}
		delete(expected, name)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(expected) > 0 {
		return fmt.Errorf("rollout requires %d pending migrations", len(expected))
	}
	return nil
}
