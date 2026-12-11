package main

import (
	"context"
	"errors"
	"flag"
	"os"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/logging"
	"github.com/mrzlkvvv/SdalGIABot/internal/service"
)

func main() {
	probe := flag.Bool("healthcheck", false, "check local readiness")
	flag.Parse()
	logger := logging.New("bot")
	if *probe {
		port := os.Getenv("BOT_HEALTH_PORT")
		if port == "" {
			port = "8080"
		}
		if err := service.Check(port); err != nil {
			logger.Error("healthcheck failed", "error", err)
			os.Exit(1)
		}
		return
	}
	if err := service.Run(20*time.Second, run); err != nil {
		logger.Error("bot stopped", "error", err)
		os.Exit(1)
	}
}

func run(_, _ context.Context) error {
	// TODO: Открыть хранилище, применить миграции и запустить Telegram polling и доставку outbox.
	return errors.New("polling for Telegram and outbox delivery not implemented")
}
