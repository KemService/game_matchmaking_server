package postgres

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/KemNetServices/game_matchmaking_server/migrations"
)

// migrationLockID là khóa advisory dùng chung cho mọi instance chạy migration.
const migrationLockID int64 = 0x6d6d5f6d696772 // "mm_migr"

// Migrate áp dụng các file migrations/*.sql chưa có trong schema_migrations.
// Trong lúc chạy, phiên kết nối giữ pg_advisory_lock để nhiều instance không chạy song song.
// Version đã có được bỏ qua, nên gọi lại nhiều lần vẫn an toàn.
func (db *DB) Migrate(ctx context.Context) error {
	return db.MigrateFS(ctx, migrations.FS)
}

// MigrateFS áp dụng các file *.sql trong fsys theo thứ tự tên file.
func (db *DB) MigrateFS(ctx context.Context, fsys fs.FS) error {
	ctx, cancel := withTimeout(ctx, 2*time.Minute)
	defer cancel()

	conn, err := db.Pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire migration connection: %w", err)
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLockID); err != nil {
		return fmt.Errorf("acquire migration advisory lock: %w", err)
	}
	defer func() {
		unlockCtx, unlockCancel := context.WithTimeout(context.WithoutCancel(ctx), defaultTimeout)
		defer unlockCancel()
		if _, err := conn.Exec(unlockCtx, "SELECT pg_advisory_unlock($1)", migrationLockID); err != nil {
			slog.Warn("release migration advisory lock failed", "error", err.Error())
		}
	}()

	if _, err := conn.Exec(ctx, `
CREATE TABLE IF NOT EXISTS schema_migrations (
    version     TEXT PRIMARY KEY,
    applied_at  TIMESTAMPTZ NOT NULL DEFAULT now()
)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	names, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return fmt.Errorf("list migrations: %w", err)
	}
	sort.Strings(names)

	for _, name := range names {
		version := strings.TrimSuffix(name, ".sql")
		var applied bool
		if err := conn.QueryRow(ctx,
			"SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)", version,
		).Scan(&applied); err != nil {
			return fmt.Errorf("check migration %s: %w", version, err)
		}
		if applied {
			continue
		}
		body, err := fs.ReadFile(fsys, name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", version, err)
		}
		if err := applyMigration(ctx, conn.Conn(), version, string(body)); err != nil {
			return err
		}
	}
	return nil
}

func applyMigration(ctx context.Context, conn *pgx.Conn, version, body string) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin migration %s: %w", version, err)
	}
	defer func() {
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultTimeout)
		defer cancel()
		if err := tx.Rollback(rollbackCtx); err != nil && err != pgx.ErrTxClosed {
			slog.Warn("rollback migration transaction failed", "version", version, "error", err.Error())
		}
	}()

	// File mẫu tự mở transaction bằng BEGIN/COMMIT. COMMIT bên trong file kết thúc
	// transaction đang mở, nên file vẫn chạy nguyên khối trong một transaction.
	// Simple protocol cho phép chạy nhiều câu lệnh trong một file SQL.
	if _, err := tx.Exec(ctx, body, pgx.QueryExecModeSimpleProtocol); err != nil {
		return fmt.Errorf("apply migration %s: %w", version, err)
	}

	if _, err := conn.Exec(ctx,
		"INSERT INTO schema_migrations (version) VALUES ($1) ON CONFLICT (version) DO NOTHING", version,
	); err != nil {
		return fmt.Errorf("record migration %s: %w", version, err)
	}

	if err := tx.Commit(ctx); err != nil && err != pgx.ErrTxClosed {
		return fmt.Errorf("commit migration %s: %w", version, err)
	}
	return nil
}
