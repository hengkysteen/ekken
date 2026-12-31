package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"ekken/banner"
	"ekken/cmd"
	"ekken/embed"
	"ekken/internal/api"
	"ekken/internal/db"
	"ekken/internal/logger"

	_ "ekken/internal/features"
	_ "ekken/nodes"
)

func main() {
	if err := run(); err != nil {
		logger.Error("Ekken failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg := cmd.Execute()

	logger.NewCleanLogger(cfg.Verbose)

	listenAddress, err := cfg.LocalListenAddress()
	if err != nil {
		return err
	}

	database, err := db.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer database.Close()

	server := api.NewServer(cfg, database)
	defer server.Close()
	engine := server.Engine()

	embed.ServeEmbedded(engine, cfg.Mode)

	if cfg.Mode == "production" {
		banner.PrintProd(cfg.AppVersion, cfg.Address)
	} else {
		banner.PrintDev(cfg.AppVersion, cfg.Address)
	}

	logger.Info("Server is running", "address", cfg.Address)
	devUIPort := 0
	if cfg.Mode == "development" {
		devUIPort = cfg.DevUIPort
	}
	httpServer := &http.Server{
		Addr:    listenAddress,
		Handler: api.LocalOnly(engine, cfg.Port, devUIPort),
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	served := make(chan error, 1)
	go func() { served <- httpServer.ListenAndServe() }()
	select {
	case err := <-served:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			_ = httpServer.Close()
			return err
		}
		return nil
	}
}
