package main

import (
	"context"
	"errors"
	"flag"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/app"
	"github.com/mrzlkvvv/SdalGIABot/internal/logging"
	"github.com/mrzlkvvv/SdalGIABot/internal/messengers/telegram"
	"github.com/mrzlkvvv/SdalGIABot/internal/postgres"
	"github.com/mrzlkvvv/SdalGIABot/internal/service"
)

func main() {
	probe := flag.Bool("healthcheck", false, "check local readiness")
	flag.Parse()
	if *probe {
		port := os.Getenv("BOT_HEALTH_PORT")
		if port == "" {
			port = "8080"
		}
		if err := service.Check(port); err != nil {
			logging.New("bot").Error("healthcheck failed", "error", err)
			os.Exit(1)
		}
		return
	}
	if err := logging.Run("bot", func() error {
		return service.Run(20*time.Second, run)
	}); err != nil {
		os.Exit(1)
	}
}

func run(intake, work context.Context) error {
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
	admins, err := parseAdminIDs(os.Getenv("TELEGRAM_ADMIN_IDS"))
	if err != nil {
		return err
	}
	client, err := telegram.New(os.Getenv("TELEGRAM_BOT_TOKEN"), os.Getenv("PROXY_URL"))
	if err != nil {
		return err
	}
	client.AdminIDs = admins
	bot := app.Bot{Inbox: app.Conversation{AdminIDs: admins, Store: store, Send: client.Send}, Outbox: store, Messengers: []app.Messenger{client}}
	intake, stop := context.WithCancel(intake)
	defer stop()
	var polling, delivery atomic.Int64
	client.OnProgress = func() { polling.Store(time.Now().Unix()) }
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		threshold := time.Now().Unix() - 30
		if intake.Err() != nil || polling.Load() < threshold || delivery.Load() < threshold || store.DB.PingContext(ctx) != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	port := os.Getenv("BOT_HEALTH_PORT")
	if port == "" {
		port = "8080"
	}
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return err
	}
	server := http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second}
	done := make(chan error, 3)
	go func() {
		err := server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		done <- err
		stop()
	}()
	go func() {
		done <- client.Receive(intake, bot.Inbox)
		stop()
	}()
	go func() {
		done <- bot.Deliver(intake, work, client, func() { delivery.Store(time.Now().Unix()) })
		stop()
	}()
	<-intake.Done()
	shutdown, cancel := context.WithTimeout(work, 2*time.Second)
	defer cancel()
	err = server.Shutdown(shutdown)
	for range 3 {
		if workerErr := <-done; !errors.Is(workerErr, context.Canceled) {
			err = errors.Join(err, workerErr)
		}
	}
	return err
}
