package postgres

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	"github.com/jmoiron/sqlx"
)

const (
	MigrationsDir = "sql/migrations"
	migrationLock = int64(0x7364616c67696101)
)

type migration struct {
	version int64
	name    string
}

// Migrate применяет новые версии под общей для обоих процессов блокировкой.
func (s *Store) Migrate(ctx context.Context, files fs.FS) error {
	migrations, err := readMigrations(files)
	if err != nil {
		return err
	}
	return s.InTransaction(ctx, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationLock); err != nil {
			return fmt.Errorf("lock schema migrations: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			CREATE TABLE IF NOT EXISTS schema_migrations (
				version BIGINT PRIMARY KEY
			)
		`); err != nil {
			return fmt.Errorf("create schema migration history: %w", err)
		}
		var applied []int64
		if err := tx.SelectContext(ctx, &applied, `SELECT version FROM schema_migrations ORDER BY version`); err != nil {
			return fmt.Errorf("read schema migration history: %w", err)
		}
		for i, version := range applied {
			if i >= len(migrations) || migrations[i].version != version {
				return fmt.Errorf("applied migration %d does not match local migration history", version)
			}
		}
		for _, migration := range migrations[len(applied):] {
			query, err := fs.ReadFile(files, migration.name)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, string(query)); err != nil {
				return fmt.Errorf("apply migration %s: %w", migration.name, err)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, migration.version); err != nil {
				return fmt.Errorf("record migration %s: %w", migration.name, err)
			}
		}
		return nil
	})
}

func readMigrations(files fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, err
	}
	var migrations []migration
	versions := make(map[int64]bool)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".up.sql") {
			continue
		}
		prefix, _, _ := strings.Cut(entry.Name(), "_")
		version, err := strconv.ParseInt(prefix, 10, 64)
		if err != nil || version <= 0 {
			return nil, fmt.Errorf("invalid migration version in %s", entry.Name())
		}
		if versions[version] {
			return nil, fmt.Errorf("duplicate migration version %d", version)
		}
		versions[version] = true
		migrations = append(migrations, migration{version: version, name: entry.Name()})
	}
	if len(migrations) == 0 {
		return nil, errors.New("no up migrations found")
	}
	sort.Slice(migrations, func(i, j int) bool { return migrations[i].version < migrations[j].version })
	return migrations, nil
}
