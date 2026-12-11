package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// Run отменяет intake по SIGTERM или SIGINT. Цикл должен прекратить приём
// новых задач при отмене intake и дождаться активных операций перед возвратом.
// Активные операции используют work, который отменяется при истечении grace.
func Run(grace time.Duration, worker func(intake, work context.Context) error) error {
	intake, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(intake, grace, worker)
}

func run(intake context.Context, grace time.Duration, worker func(intake, work context.Context) error) error {
	work, cancel := context.WithCancel(context.WithoutCancel(intake))
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- worker(intake, work) }()

	var err error
	select {
	case err = <-done:
	case <-intake.Done():
		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case err = <-done:
		case <-timer.C:
			return fmt.Errorf("graceful shutdown exceeded %s: %w", grace, context.DeadlineExceeded)
		}
	}
	if intake.Err() != nil && errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}
