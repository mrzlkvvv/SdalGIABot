package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/app"
	"github.com/mrzlkvvv/SdalGIABot/internal/logging"
	"github.com/mrzlkvvv/SdalGIABot/internal/postgres"
	"github.com/mrzlkvvv/SdalGIABot/internal/providers/nimro"
	"github.com/mrzlkvvv/SdalGIABot/internal/service"
)

func main() {
	probe := flag.Bool("healthcheck", false, "check local readiness")
	flag.Parse()
	logger := logging.New("updater")
	if *probe {
		if err := service.Check(healthPort()); err != nil {
			logger.Error("healthcheck failed", "error", err)
			os.Exit(1)
		}
		return
	}
	if err := service.Run(30*time.Second, func(intake, work context.Context) error {
		return run(intake, work, logger)
	}); err != nil {
		logger.Error("updater stopped", "error", err)
		os.Exit(1)
	}
}

func healthPort() string {
	if port := os.Getenv("UPDATER_HEALTH_PORT"); port != "" {
		return port
	}
	return "8081"
}

func run(intake, work context.Context, logger *slog.Logger) error {
	dsn := os.Getenv("DATABASE_DSN")
	if dsn == "" {
		return errors.New("DATABASE_DSN is required")
	}
	updater, err := updaterConfig()
	if err != nil {
		return err
	}
	store, err := postgres.Open(intake, dsn)
	if err != nil {
		return err
	}
	defer func() { _ = store.DB.Close() }()
	if err := store.Migrate(intake, os.DirFS(postgres.MigrationsDir)); err != nil {
		return err
	}
	updater.Queue = store
	updater.Leadership = store
	updater.Reports.Store = store
	updater.Providers = []app.Provider{&nimro.Client{}}
	updater.Logger = logger
	return serveUpdater(intake, work, store, updater)
}

func updaterConfig() (app.Updater, error) {
	var updater app.Updater
	for _, interval := range []struct {
		name     string
		value    *time.Duration
		fallback time.Duration
	}{
		{"UPDATER_PROBE_SECONDS", &updater.Reports.ProbeInterval, time.Hour},
		{"UPDATER_PENDING_SECONDS", &updater.Reports.PendingInterval, 15 * time.Minute},
		{"UPDATER_REFRESH_SECONDS", &updater.Reports.RefreshInterval, time.Hour},
		{"UPDATER_RETRY_SECONDS", &updater.RetryInterval, time.Minute},
	} {
		raw := os.Getenv(interval.name)
		if raw == "" {
			*interval.value = interval.fallback
			continue
		}
		seconds, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || seconds == 0 {
			return app.Updater{}, fmt.Errorf("%s must be a positive number of seconds", interval.name)
		}
		*interval.value = time.Duration(seconds) * time.Second
	}
	return updater, nil
}

func serveUpdater(intake, work context.Context, store *postgres.Store, updater app.Updater) error {
	intake, stop := context.WithCancel(intake)
	defer stop()
	var progress atomic.Pointer[time.Time]
	updater.OnProgress = func() {
		now := time.Now()
		progress.Store(&now)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		last := progress.Load()
		if intake.Err() != nil || last == nil || time.Since(*last) > 30*time.Second {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if err := store.DB.PingContext(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	server := http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second}
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", healthPort()))
	if err != nil {
		return err
	}
	served := make(chan error, 1)
	go func() {
		err := server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		served <- err
		stop()
	}()
	runErr := updater.Run(intake, work)
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(work), 2*time.Second)
	defer cancel()
	shutdownErr := server.Shutdown(shutdown)
	return errors.Join(runErr, shutdownErr, <-served)
}
