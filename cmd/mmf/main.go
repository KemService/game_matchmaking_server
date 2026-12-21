package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/googleforgames/open-match2/v2/pkg/pb"
	"google.golang.org/grpc"

	"github.com/KemNetServices/game_matchmaking_server/internal/config"
	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/httpx"
	"github.com/KemNetServices/game_matchmaking_server/internal/logging"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchfunction"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

func main() {
	if httpx.HealthcheckRequested(os.Args[1:]) {
		addr := os.Getenv("MMF_HTTP_ADDR")
		if addr == "" {
			addr = ":9102"
		}
		os.Exit(httpx.HealthcheckExitCode(addr))
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "mmf:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.LoadMMF()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	logger, err := logging.Setup(cfg.LogLevel)
	if err != nil {
		return err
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

	cache := configcache.New(rdb, postgres.NewRepo(db), time.Duration(cfg.ConfigResyncIntervalSec)*time.Second, logger)
	if err := cache.Start(ctx); err != nil {
		return err
	}
	logger.Info("configuration cache loaded")

	grpcListener, err := net.Listen("tcp", cfg.MMFGRPCAddr)
	if err != nil {
		return fmt.Errorf("listen grpc: %w", err)
	}
	grpcServer := grpc.NewServer()
	pb.RegisterMatchMakingFunctionServiceServer(grpcServer, matchfunction.NewService(cache, logger))

	httpListener, err := net.Listen("tcp", cfg.MMFHTTPAddr)
	if err != nil {
		if closeErr := grpcListener.Close(); closeErr != nil {
			logger.Warn("close grpc listener failed", "error", closeErr.Error())
		}
		return fmt.Errorf("listen http: %w", err)
	}
	httpServer := &http.Server{
		Handler:           healthHandler(rdb, cache),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 2)
	go func() {
		logger.Info("mmf grpc listening", "addr", cfg.MMFGRPCAddr)
		if err := grpcServer.Serve(grpcListener); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			errCh <- fmt.Errorf("grpc server: %w", err)
		}
	}()
	go func() {
		logger.Info("mmf http listening", "addr", cfg.MMFHTTPAddr)
		if err := httpServer.Serve(httpListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("http server: %w", err)
		}
	}()

	select {
	case err := <-errCh:
		grpcServer.Stop()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		if shutdownErr := httpServer.Shutdown(shutdownCtx); shutdownErr != nil {
			logger.Warn("shutdown http server failed", "error", shutdownErr.Error())
		}
		return err
	case <-ctx.Done():
	}

	logger.Info("mmf shutting down")
	stopped := make(chan struct{})
	go func() {
		grpcServer.GracefulStop()
		close(stopped)
	}()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()
	select {
	case <-stopped:
	case <-shutdownCtx.Done():
		grpcServer.Stop()
	}
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown http server: %w", err)
	}
	return nil
}

func healthHandler(rdb *redisstore.Store, cache *configcache.Cache) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		if err := httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"}); err != nil {
			return
		}
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := rdb.Ping(ctx); err != nil {
			if writeErr := httpx.WriteError(w, http.StatusServiceUnavailable, "INTERNAL_ERROR", "redis is not ready", nil); writeErr != nil {
				return
			}
			return
		}
		if !cache.Loaded() {
			if writeErr := httpx.WriteError(w, http.StatusServiceUnavailable, "INTERNAL_ERROR", "config cache is not loaded", nil); writeErr != nil {
				return
			}
			return
		}
		if err := httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"}); err != nil {
			return
		}
	})
	return httpx.Middleware(mux)
}
