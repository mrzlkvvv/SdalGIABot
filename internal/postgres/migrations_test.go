package postgres

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is required for PostgreSQL integration tests")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = admin.Close() })
	schema := fmt.Sprintf("sdalgia_test_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(t.Context(), "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg.RuntimeParams["search_path"] = schema
	db := sqlx.NewDb(stdlib.OpenDB(*cfg), "pgx")
	t.Cleanup(func() { _ = db.Close() })
	return &Store{DB: db}
}

func TestMigrateConcurrentAndRetry(t *testing.T) {
	store := testStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	files := os.DirFS("../../" + MigrationsDir)

	results := make(chan error, 2)
	for range 2 {
		go func() { results <- store.Migrate(ctx, files) }()
	}
	if err := errors.Join(<-results, <-results); err != nil {
		t.Fatal(err)
	}

	local, err := readMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	migrations := fstest.MapFS{}
	for _, migration := range local {
		query, err := fs.ReadFile(files, migration.name)
		if err != nil {
			t.Fatal(err)
		}
		migrations[migration.name] = &fstest.MapFile{Data: query}
	}
	const extra = "999999_test_extra.up.sql"
	migrations[extra] = &fstest.MapFile{Data: []byte("CREATE TABLE extra (id BIGINT); SELECT invalid_column FROM extra;")}
	if err := store.Migrate(ctx, migrations); err == nil {
		t.Fatal("broken migration succeeded")
	}
	migrations[extra].Data = []byte("CREATE TABLE extra (id BIGINT);")
	if err := store.Migrate(ctx, migrations); err != nil {
		t.Fatal(err)
	}
	var versions int
	if err := store.DB.GetContext(ctx, &versions, "SELECT count(*) FROM schema_migrations"); err != nil {
		t.Fatal(err)
	}
	if versions != len(local)+1 {
		t.Fatalf("migration count = %d, want %d", versions, len(local)+1)
	}
}
