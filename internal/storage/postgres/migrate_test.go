package postgres

import (
	"context"
	"os"
	"testing"
	"time"
)

func testDatabaseURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		url = os.Getenv("DATABASE_URL")
	}
	if url == "" {
		t.Skip("bỏ qua test migration: chưa đặt TEST_DATABASE_URL hoặc DATABASE_URL cho PostgreSQL test")
	}
	return url
}

func TestMigrateTwiceIsIdempotent(t *testing.T) {
	url := testDatabaseURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	db, err := Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer db.Close()

	for i := 0; i < 2; i++ {
		if err := db.Migrate(ctx); err != nil {
			t.Fatalf("migrate lần %d: %v", i+1, err)
		}
	}

	for _, table := range []string{"admin_users", "games", "registration_keys", "game_servers", "audit_logs"} {
		var exists bool
		if err := db.Pool.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = 'public' AND table_name = $1)`,
			table,
		).Scan(&exists); err != nil {
			t.Fatalf("check table %s: %v", table, err)
		}
		if !exists {
			t.Errorf("thiếu bảng %s", table)
		}
	}

	var versions int
	if err := db.Pool.QueryRow(ctx,
		`SELECT count(*) FROM schema_migrations WHERE version = '001_init'`,
	).Scan(&versions); err != nil {
		t.Fatalf("check schema_migrations: %v", err)
	}
	if versions != 1 {
		t.Errorf("schema_migrations có %d dòng 001_init, muốn 1", versions)
	}
}
