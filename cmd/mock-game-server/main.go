package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/config"
	"github.com/KemNetServices/game_matchmaking_server/internal/logging"
	"github.com/KemNetServices/game_matchmaking_server/internal/mockgs"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "mock-game-server:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.LoadMockGameServer()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	logger, err := logging.Setup(cfg.LogLevel)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := mockgs.New(mockgs.Options{
		ServerID:          cfg.ServerID,
		GameID:            cfg.GameID,
		Region:            cfg.Region,
		ClientHost:        cfg.ClientHost,
		ClientPort:        cfg.ClientPort,
		ControlURL:        cfg.ControlURL,
		MaxRooms:          cfg.MaxRooms,
		Secret:            cfg.GameServerSecret,
		ForceHealthStatus: cfg.MockGSForceHealthStatus,
		RegisterURL:       cfg.MatchmakingRegisterURL,
		RegistrationKey:   cfg.MMRegistrationKey,
		RetryMax:          cfg.RegisterRetryMax,
		Logger:            logger,
	})

	controlListener, err := net.Listen("tcp", cfg.ControlListenAddr)
	if err != nil {
		return fmt.Errorf("listen control: %w", err)
	}
	clientListener, err := net.Listen("tcp", cfg.MockGSClientListenAddr)
	if err != nil {
		if closeErr := controlListener.Close(); closeErr != nil {
			logger.Warn("close control listener failed", "error", closeErr.Error())
		}
		return fmt.Errorf("listen client: %w", err)
	}

	controlServer := &http.Server{Handler: srv.ControlHandler(), ReadHeaderTimeout: 10 * time.Second}
	clientServer := &http.Server{Handler: srv.ClientHandler(), ReadHeaderTimeout: 10 * time.Second}
	errCh := make(chan error, 2)
	go func() {
		logger.Info("mock-game-server control listening", "addr", cfg.ControlListenAddr, "server_id", cfg.ServerID)
		if err := controlServer.Serve(controlListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("control server: %w", err)
		}
	}()
	go func() {
		logger.Info("mock-game-server client listening", "addr", cfg.MockGSClientListenAddr, "server_id", cfg.ServerID)
		if err := clientServer.Serve(clientListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("client server: %w", err)
		}
	}()

	cleanupDone := make(chan struct{})
	go srv.RunCleanup(cleanupDone)

	regCtx, cancelReg := context.WithCancel(context.Background())
	regDone := make(chan struct{})
	go func() {
		defer close(regDone)
		srv.Register(regCtx)
	}()

	var runErr error
	select {
	case runErr = <-errCh:
	case <-ctx.Done():
	}

	logger.Info("mock-game-server shutting down", "server_id", cfg.ServerID)
	cancelReg()
	<-regDone
	close(cleanupDone)

	if cfg.DeregisterOnShutdown && srv.Registered() {
		if err := srv.Deregister(context.Background()); err != nil {
			logger.Warn("deregister failed", "server_id", cfg.ServerID, "error", err.Error())
		}
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	var wg sync.WaitGroup
	for _, hs := range []*http.Server{controlServer, clientServer} {
		wg.Add(1)
		go func(hs *http.Server) {
			defer wg.Done()
			if err := hs.Shutdown(shutdownCtx); err != nil {
				logger.Warn("shutdown http server failed", "error", err.Error())
			}
		}(hs)
	}
	wg.Wait()
	return runErr
}
