package service

import (
	"context"
	"errors"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestRunDrainsOnSignal(t *testing.T) {
	for _, sig := range []os.Signal{syscall.SIGTERM, os.Interrupt} {
		t.Run(sig.String(), func(t *testing.T) {
			started := make(chan struct{})
			draining := make(chan error, 1)
			finish := make(chan struct{})
			defer close(finish)
			done := make(chan error, 1)

			go func() {
				done <- Run(3*time.Second, func(intake, work context.Context) error {
					close(started)
					<-intake.Done()
					draining <- work.Err()
					select {
					case <-finish:
						return intake.Err()
					case <-work.Done():
						return work.Err()
					}
				})
			}()
			<-started
			process, err := os.FindProcess(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			if err := process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-draining:
				if err != nil {
					t.Fatalf("active work canceled on signal: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("signal did not stop intake")
			}
			select {
			case err := <-done:
				t.Fatalf("returned before active work finished: %v", err)
			default:
			}
			select {
			case finish <- struct{}{}:
			case err := <-done:
				t.Fatalf("returned before active work could finish: %v", err)
			}
			if err := <-done; err != nil {
				t.Fatalf("graceful exit failed: %v", err)
			}
		})
	}
}

func TestRunCancelsWorkAtDeadline(t *testing.T) {
	intake, stop := context.WithCancel(t.Context())
	defer stop()
	active := make(chan context.Context, 1)
	release := make(chan struct{})
	defer close(release)

	err := run(intake, 20*time.Millisecond, func(_, work context.Context) error {
		active <- work
		stop()
		<-release
		return nil
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want deadline exceeded", err)
	}
	if err := (<-active).Err(); !errors.Is(err, context.Canceled) {
		t.Fatalf("active work context error = %v, want canceled", err)
	}
}
