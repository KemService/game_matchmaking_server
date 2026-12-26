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

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
	"github.com/KemNetServices/game_matchmaking_server/internal/config"
	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/director"
	"github.com/KemNetServices/game_matchmaking_server/internal/frontend"
	"github.com/KemNetServices/game_matchmaking_server/internal/httpx"
	"github.com/KemNetServices/game_matchmaking_server/internal/logging"
	"github.com/KemNetServices/game_matchmaking_server/internal/openmatch"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/KemNetServices/game_matchmaking_server/internal/tickets"
)

func main() {
	if httpx.HealthcheckRequested(os.Args[1:]) {
		addr := os.Getenv("FRONTEND_HTTP_ADDR")
		if addr == "" {
			addr = ":8080"
		}
		os.Exit(httpx.HealthcheckExitCode(addr))
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "frontend:", err)
		os.Exit(1)
	}
}

func newAuthClient(cfg *config.Config) (auth.UserAuthClient, error) {
	if cfg.AuthMode != "enabled" {
		return nil, nil
	}
	return auth.NewHTTPUserAuthClient(cfg.UserServiceURL, time.Duration(cfg.UserServiceTimeoutMS)*time.Millisecond, cfg.UserServiceSecret, cfg.UserServiceMaxResponseKB<<10, time.Duration(cfg.UserServiceDataTokenTTL)*time.Second)
}

func run() error {
	cfg, err := config.LoadFrontend()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	logger, err := logging.Setup(cfg.LogLevel)
	if err != nil {
		return err
	}

	authClient, err := newAuthClient(cfg)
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

	ticketTTL := time.Duration(cfg.TicketStateTTLSec) * time.Second
	frontendID := frontend.NewFrontendID()
	customMatchAllocator := director.NewAllocator(rdb, cache, repo, cfg.RegistrationAllowedControlCIDRs, time.Duration(cfg.AcceptTimeoutMS)*time.Millisecond, time.Duration(cfg.ServerCooldownSec)*time.Second, cfg.ServerOfflineFailureThreshold, logger)
	customMatchAllocator.UserDataURL = cfg.UserDataURL
	svc := frontend.NewServer(rdb, tickets.NewStore(rdb, ticketTTL), cache, om, authClient, frontend.Options{
		CustomMatchAllocator: customMatchAllocator,
		FrontendID:           frontendID,
		AuthEnabled:          cfg.AuthMode == "enabled",
		DefaultRegion:        cfg.DefaultRegion,
		RateLimitIPPerMin:    cfg.RateLimitIPPerMin,
		RateLimitUserPerMin:  cfg.RateLimitUserPerMin,
		TicketStateTTL:       ticketTTL,
		WSMaxMessageBytes:    cfg.WSMaxMessageBytes,
		WSIdleTimeout:        time.Duration(cfg.WSIdleTimeoutSec) * time.Second,
		WSAllowedOrigins:     cfg.WSAllowedOrigins,
		TrustProxyHeaders:    cfg.TrustProxyHeaders,
		PingInterval:         15 * time.Second,

		CustomMatchStartTimeout: time.Duration(cfg.CustomMatchStartTimeoutSec) * time.Second,
		TeamMatchSearchTimeout:  time.Duration(cfg.TeamMatchSearchTimeoutSec) * time.Second,
		MatchReturnTimeout:      time.Duration(cfg.MatchReturnTimeoutSec) * time.Second,
	}, logger)

	mux := http.NewServeMux()
	svc.Register(mux)
	go svc.RunCustomMatchCleanup(ctx)

	listener, err := net.Listen("tcp", cfg.FrontendHTTPAddr)
	if err != nil {
		return fmt.Errorf("listen http: %w", err)
	}
	httpServer := &http.Server{
		Handler:           httpx.Middleware(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		logger.Info("frontend listening", "addr", cfg.FrontendHTTPAddr, "frontend_id", frontendID, "auth_mode", cfg.AuthMode)
		if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("http server: %w", err)
		}
	}()

	var runErr error
	select {
	case runErr = <-errCh:
	case <-ctx.Done():
	}

	logger.Info("frontend shutting down")
	svc.Shutdown()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil && runErr == nil {
		runErr = fmt.Errorf("shutdown http server: %w", err)
	}
	return runErr
}
