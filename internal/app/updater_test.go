package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

type lookupFailure struct{ err error }

func (lookupFailure) ID() string { return domain.Nimro }
func (p lookupFailure) Lookup(context.Context, domain.Profile) (domain.Report, error) {
	return domain.Report{}, p.err
}

type retryRecorder struct {
	ResultQueue
	job  Job
	next time.Time
}

func (r *retryRecorder) RetryJob(_ context.Context, job Job, next time.Time) error {
	r.job = job
	r.next = next
	return nil
}

func TestUpdaterUsesPendingIntervalForUnknownReportFormat(t *testing.T) {
	const retry, pending = time.Minute, time.Hour
	tests := []struct {
		name string
		err  error
		want time.Duration
	}{
		{"network", errors.New("connection reset"), retry},
		{"format", ErrReportFormat, pending},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			queue := &retryRecorder{}
			updater := Updater{Queue: queue, Reports: Reports{PendingInterval: pending}, RetryInterval: retry}
			job := Job{ID: "job", ClaimID: "current"}
			earliest := time.Now().Add(tt.want)
			if err := updater.process(t.Context(), lookupFailure{tt.err}, logger, job); err != nil {
				t.Fatal(err)
			}
			if queue.job != job || queue.next.Before(earliest) || queue.next.After(time.Now().Add(tt.want)) {
				t.Fatalf("unexpected retry: job %+v, time %v", queue.job, queue.next)
			}
		})
	}
}
