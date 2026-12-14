package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Getenv); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string) error {
	if len(args) > 1 || (len(args) == 1 && args[0] != "migrate" && args[0] != "coordinator" && args[0] != "fixture-worker" && args[0] != "event-relay") {
		return errors.New("usage: agentdock [migrate|coordinator|fixture-worker|event-relay]")
	}
	cfg, err := loadConfig(getenv)
	if err != nil {
		return err
	}
	if len(args) == 1 {
		switch args[0] {
		case "coordinator":
			return serveCoordinator(ctx, cfg.db)
		case "event-relay":
			endpoint := getenv("AGENTDOCK_NATS_URL")
			if endpoint == "" {
				return errors.New("event relay requires AGENTDOCK_NATS_URL")
			}
			runEventRelay(ctx, cfg.db, endpoint)
			return nil
		case "fixture-worker":
			workerID := getenv("AGENTDOCK_WORKER_ID")
			if workerID == "" && getenv("HOSTNAME") != "" {
				workerID = "fixture-" + getenv("HOSTNAME")
			}
			return runFixtureWorker(ctx, cfg.db, workerID, getenv("AGENTDOCK_NATS_URL"))
		}
		migrationCtx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		return cfg.db.Migrate(migrationCtx)
	}

	var listenerConfig net.ListenConfig
	listener, err := listenerConfig.Listen(ctx, "tcp", cfg.listenAddr)
	if err != nil {
		return fmt.Errorf("start gateway: %w", err)
	}
	mux := http.NewServeMux()
	mux.Handle("/", newHealthHandler(cfg.db.PingContext, time.Second))
	registerRunRoutes(mux, cfg.db)
	registerScheduleRoutes(mux, cfg.db)
	registerTriggerRoutes(mux, cfg.db, []byte(getenv("AGENTDOCK_WEBHOOK_SECRET")))
	go runScheduleLoop(ctx, cfg.db)
	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()

	log.Printf("gateway listening on %s", listener.Addr())
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			_ = server.Close()
			return err
		}
		return nil
	}
}
