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
	// TODO: open sqlx store, apply migrations and supervise Telegram polling and outbox delivery.
	logger.Error("Telegram polling and outbox delivery not implemented")
	os.Exit(1)
}
