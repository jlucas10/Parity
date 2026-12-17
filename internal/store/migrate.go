package store

import (
	"context"
	"fmt"
	"io/fs"
	"sort"

	"parity/migrations"
)

// Migrate applies every migration that has not run yet, in filename order.
// Applied versions are recorded in the schema_migrations table.
//
// Known limit: two programs migrating at the same moment could collide. We
// only run one normalizer for now, so this stays simple.
func (s *Store) Migrate(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    text PRIMARY KEY,
		applied_at timestamptz NOT NULL DEFAULT now())`)
	if err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	files, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		return err
	}
	sort.Strings(files) // 0001_..., 0002_... sort into the right order

	for _, file := range files {
		var done bool
		err := s.pool.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, file).Scan(&done)
		if err != nil {
			return fmt.Errorf("check %s: %w", file, err)
		}
		if done {
			continue
		}

		sql, err := fs.ReadFile(migrations.FS, file)
		if err != nil {
			return err
		}

		// One transaction per migration: either all of it applies, or none.
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			tx.Rollback(ctx)
			return fmt.Errorf("apply %s: %w", file, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, file); err != nil {
			tx.Rollback(ctx)
			return fmt.Errorf("record %s: %w", file, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit %s: %w", file, err)
		}
	}
	return nil
}
