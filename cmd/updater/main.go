package main

import (
	"context"
	"errors"
	"flag"
	"os"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/logging"
	"github.com/mrzlkvvv/SdalGIABot/internal/postgres"
	"github.com/mrzlkvvv/SdalGIABot/internal/service"
)

func main() {
	probe := flag.Bool("healthcheck", false, "check local readiness")
	flag.Parse()
	logger := logging.New("updater")
	if *probe {
		port := os.Getenv("UPDATER_HEALTH_PORT")
		if port == "" {
			port = "8081"
		}
		if err := service.Check(port); err != nil {
			logger.Error("healthcheck failed", "error", err)
			os.Exit(1)
		}
		return
	}
	if err := service.Run(30*time.Second, run); err != nil {
		logger.Error("updater stopped", "error", err)
		os.Exit(1)
	}
}

func run(intake, _ context.Context) error {
	dsn := os.Getenv("DATABASE_DSN")
	if dsn == "" {
		return errors.New("DATABASE_DSN is required")
	}
	store, err := postgres.Open(intake, dsn)
	if err != nil {
		return err
	}
	defer func() { _ = store.DB.Close() }()
	if err := store.Migrate(intake, os.DirFS(postgres.MigrationsDir)); err != nil {
		return err
	}
	// TODO: Запустить планирование и обработку результатов.
	return errors.New("provider scheduling and result processing not implemented")
}
