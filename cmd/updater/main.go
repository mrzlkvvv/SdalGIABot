package main

import (
	"flag"
	"github.com/mrzlkvvv/SdalGIABot/internal/logging"
	"github.com/mrzlkvvv/SdalGIABot/internal/service"
	"os"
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
	// TODO: open sqlx store, apply migrations and supervise provider scheduling and result processing.
	logger.Error("provider scheduling and result processing not implemented")
	os.Exit(1)
}
