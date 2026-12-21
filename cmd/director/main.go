package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/config"
	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/director"
	"github.com/KemNetServices/game_matchmaking_server/internal/httpx"
	"github.com/KemNetServices/game_matchmaking_server/internal/logging"
	"github.com/KemNetServices/game_matchmaking_server/internal/openmatch"
	"github.com/KemNetServices/game_matchmaking_server/internal/servers"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/KemNetServices/game_matchmaking_server/internal/tickets"
)

func main() {
	if httpx.HealthcheckRequested(os.Args[1:]) {
		addr := os.Getenv("DIRECTOR_HTTP_ADDR")
		if addr == "" {
			addr = ":9103"
		}
		os.Exit(httpx.HealthcheckExitCode(addr))
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "director:", err)
		os.Exit(1)
	}
}

func directorID() (string, error) {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "director"
	}
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate director id: %w", err)
	}
	return host + "-" + hex.EncodeToString(buf), nil
}

func run() error {
	cfg, err := config.LoadDirector()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	logger, err := logging.Setup(cfg.LogLevel)
	if err != nil {
		return err
	}
	id, err := directorID()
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
	repo := postgres.NewRepo(db)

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

	cache := configcache.New(rdb, repo, time.Duration(cfg.ConfigResyncIntervalSec)*time.Second, logger)
	if err := cache.Start(ctx); err != nil {
		return err
	}
	logger.Info("configuration cache loaded")

	om, err := openmatch.Dial(cfg.OMCoreAddr, cfg.MMFAddr)
	if err != nil {
		return err
	}
	defer func() {
		if err := om.Close(); err != nil {
			logger.Warn("close om-core connection failed", "error", err.Error())
		}
	}()

	health := servers.NewChecker(cfg.GameServerSecret, time.Duration(cfg.HealthcheckTimeoutMS)*time.Millisecond, cfg.RegistrationAllowedControlCIDRs)
	allocator := director.NewAllocator(
		rdb, cache, repo, health, cfg.GameServerSecret, cfg.RegistrationAllowedControlCIDRs,
		time.Duration(cfg.AllocateTimeoutMS)*time.Millisecond,
		time.Duration(cfg.ServerCooldownSec)*time.Second,
		cfg.ServerOfflineFailureThreshold,
		logger,
	)
	ticketStore := tickets.NewStore(rdb, time.Duration(cfg.TicketStateTTLSec)*time.Second)
	d := director.New(rdb, ticketStore, cache, om, allocator, director.Options{
		DirectorID:       id,
		Interval:         time.Duration(cfg.DirectorIntervalMS) * time.Millisecond,
		JoinTokenTTL:     cfg.JoinTokenTTLSec,
		NoServerGraceSec: int64(cfg.NoServerRequeueGraceSec),
	}, logger)

	loopCtx, stopLoop := context.WithCancel(ctx)
	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		d.Run(loopCtx)
	}()

	httpListener, err := net.Listen("tcp", cfg.DirectorHTTPAddr)
	if err != nil {
		stopLoop()
		<-loopDone
		return fmt.Errorf("listen http: %w", err)
	}
	httpServer := &http.Server{
		Handler:           healthHandler(rdb, db, cache),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		logger.Info("director http listening", "addr", cfg.DirectorHTTPAddr, "director_id", id)
		if err := httpServer.Serve(httpListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("http server: %w", err)
		}
	}()

	var runErr error
	select {
	case runErr = <-errCh:
	case <-ctx.Done():
	}

	logger.Info("director shutting down")
	stopLoop()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()
	select {
	case <-loopDone:
	case <-shutdownCtx.Done():
		logger.Warn("director loop did not stop before shutdown timeout")
	}
	if err := httpServer.Shutdown(shutdownCtx); err != nil && runErr == nil {
		runErr = fmt.Errorf("shutdown http server: %w", err)
	}
	return runErr
}

func healthHandler(rdb *redisstore.Store, db *postgres.DB, cache *configcache.Cache) http.Handler {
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
		if err := db.Ping(ctx); err != nil {
			if writeErr := httpx.WriteError(w, http.StatusServiceUnavailable, "INTERNAL_ERROR", "postgres is not ready", nil); writeErr != nil {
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
