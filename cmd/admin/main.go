package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/admin"
	"github.com/KemNetServices/game_matchmaking_server/internal/config"
	"github.com/KemNetServices/game_matchmaking_server/internal/httpx"
	"github.com/KemNetServices/game_matchmaking_server/internal/logging"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

func main() {
	if httpx.HealthcheckRequested(os.Args[1:]) {
		addr := os.Getenv("ADMIN_API_HTTP_ADDR")
		if addr == "" {
			addr = ":8082"
		}
		os.Exit(httpx.HealthcheckExitCode(addr))
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "admin:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.LoadAdminAPI()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	logger, err := logging.Setup(cfg.LogLevel)
	if err != nil {
		return err
	}

	webDir := os.Getenv("ADMIN_WEB_DIR")
	if webDir != "" {
		info, err := os.Stat(filepath.Join(webDir, "index.html"))
		if err != nil {
			return fmt.Errorf("load admin web: %w", err)
		}
		if !info.Mode().IsRegular() {
			return errors.New("ADMIN_WEB_DIR must contain a regular index.html file")
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := postgres.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()

	rdb := redisstore.New(redisstore.Options{
		Addr:     cfg.RedisAddr,
		Username: cfg.RedisUsername,
		Password: cfg.RedisPassword,
		DB:       cfg.RedisDB,
	})
	defer func() {
		if err := rdb.Close(); err != nil {
			logger.Warn("close redis failed", "error", err.Error())
		}
	}()
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	err = rdb.Ping(pingCtx)
	cancel()
	if err != nil {
		return err
	}

	if cfg.DBMigrateOnStart {
		if err := db.Migrate(ctx); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
		logger.Info("database migrations applied")
	}

	api, err := admin.New(cfg, db, rdb, logger)
	if err != nil {
		return err
	}
	if err := api.SeedAdmin(ctx); err != nil {
		return fmt.Errorf("seed admin: %w", err)
	}
	syncCtx, syncCancel := context.WithTimeout(ctx, 30*time.Second)
	err = api.SyncAll(syncCtx)
	syncCancel()
	if err != nil {
		return fmt.Errorf("load config cache: %w", err)
	}
	logger.Info("configuration cache loaded")

	handler := api.Handler()
	if webDir != "" {
		handler = admin.WithWeb(handler, os.DirFS(webDir))
	}
	srv := &http.Server{
		Addr:              cfg.AdminAPIHTTPAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		logger.Info("admin listening", "addr", cfg.AdminAPIHTTPAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
	}

	logger.Info("admin shutting down")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown http server: %w", err)
	}
	return nil
}
