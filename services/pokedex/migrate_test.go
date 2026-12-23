package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Create the schema in TestMain. A fatal setup error inside sync.Once would
// leave later tests without a schema.
func TestMain(m *testing.M) {
	dsn := os.Getenv("POKEDEX_TEST_DSN")
	if dsn == "" {
		if os.Getenv("CI") != "" {
			fmt.Fprintln(os.Stderr, "POKEDEX_TEST_DSN is not set: in CI that fails the run, "+
				"because every database test would skip and a skip reads as a pass. "+
				"`make test` sets it and starts postgres from compose.yaml.")
			os.Exit(1)
		}
		os.Exit(m.Run())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "connecting to POKEDEX_TEST_DSN: %v\n", err)
		cancel()
		os.Exit(1)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+runSchema); err != nil {
		fmt.Fprintf(os.Stderr, "creating %s: %v\n", runSchema, err)
		admin.Close()
		cancel()
		os.Exit(1)
	}
	cancel()

	code := m.Run()

	dropCtx, dropCancel := context.WithTimeout(context.Background(), 10*time.Second)
	_, _ = admin.Exec(dropCtx, "DROP SCHEMA IF EXISTS "+runSchema+" CASCADE")
	dropCancel()
	admin.Close()
	os.Exit(code)
}

// Give each process a separate schema. Tests drop and recreate tables.
var runSchema = fmt.Sprintf("test_%d_%d", os.Getpid(), time.Now().UnixNano()%1e6)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("POKEDEX_TEST_DSN")
	if dsn == "" {
		t.Skip("POKEDEX_TEST_DSN not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parsing POKEDEX_TEST_DSN: %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = runSchema

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("connecting: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("pinging: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func emptyPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := testPool(t)
	ctx := context.Background()
	const stmt = `DROP TABLE IF EXISTS battle_sides, battles, trainers,
		pokemon_moves, moves, pokemon, schema_migrations CASCADE`
	if _, err := pool.Exec(ctx, stmt); err != nil {
		t.Fatalf("emptying %s: %v", runSchema, err)
	}
	return pool
}

func TestMigrateCreatesSchema(t *testing.T) {
	pool := emptyPool(t)
	ctx := context.Background()

	if err := migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	for _, table := range []string{
		"pokemon", "moves", "pokemon_moves", "trainers", "battles", "battle_sides",
	} {
		var exists bool
		// to_regclass follows search_path. An unfiltered catalog query
		// could find a matching table in another schema.
		err := pool.QueryRow(ctx,
			`SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists)
		if err != nil {
			t.Fatalf("checking %s: %v", table, err)
		}
		if !exists {
			t.Errorf("table %s was not created", table)
		}
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	pool := emptyPool(t)
	ctx := context.Background()

	if err := migrate(ctx, pool); err != nil {
		t.Fatalf("first migrate: %v", err)
	}
	if err := migrate(ctx, pool); err != nil {
		t.Fatalf("second migrate: %v", err)
	}

	files, err := migrationFS.ReadDir("migrations")
	if err != nil {
		t.Fatalf("listing migrations: %v", err)
	}
	want := len(files)

	var count int
	if err := pool.QueryRow(ctx,
		"SELECT count(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatalf("counting: %v", err)
	}
	if count != want {
		t.Errorf("schema_migrations has %d rows, want %d - a migration ran twice", count, want)
	}
}

func TestMigrateConcurrentReplicas(t *testing.T) {
	pool := emptyPool(t)
	ctx := context.Background()

	const replicas = 4
	errs := make([]error, replicas)
	var wg sync.WaitGroup
	for i := range replicas {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = migrate(ctx, pool)
		}()
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Errorf("replica %d: %v", i, err)
		}
	}

	var count int
	if err := pool.QueryRow(ctx,
		"SELECT count(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatalf("counting: %v", err)
	}
	files, err := migrationFS.ReadDir("migrations")
	if err != nil {
		t.Fatalf("listing migrations: %v", err)
	}
	if count != len(files) {
		t.Errorf("schema_migrations has %d rows, want %d", count, len(files))
	}
}

// A qualified table name such as public.battles bypasses search_path
// and can send a test migration to the developer's own tables.
func TestMigrationsNameNoSchema(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("migrations", "*.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no migrations found; this test is looking in the wrong place")
	}
	qualified := regexp.MustCompile(`(?i)\b(public|pg_catalog|information_schema)\s*\.`)
	for _, f := range files {
		body, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(body), "\n") {
			if sql, _, _ := strings.Cut(line, "--"); qualified.MatchString(sql) {
				t.Errorf("%s:%d names a schema, which search_path cannot redirect: %s",
					f, i+1, strings.TrimSpace(line))
			}
		}
	}
}
