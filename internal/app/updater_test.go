package app

import (
	"bytes"
	"context"
	"encoding/json"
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

type failedCommit struct{ memoryReport }

func (s *failedCommit) ForCurrentJob(ctx context.Context, job Job, received time.Time, apply func(Job, ReportTx) error) (bool, error) {
	if _, err := s.memoryReport.ForCurrentJob(ctx, job, received, apply); err != nil {
		return false, err
	}
	return false, errors.New("commit failed")
}

type changedReport struct{}

func (changedReport) ID() string { return domain.Nimro }
func (changedReport) Lookup(context.Context, domain.Profile) (domain.Report, error) {
	return domain.Report{ReceivedAt: time.Now(), Results: []domain.Result{{Exam: domain.EGE, Subject: "physics"}}}, nil
}

func TestLogChangesOnlyAfterCommit(t *testing.T) {
	for _, tc := range []struct {
		store     ReportStore
		committed bool
	}{{&memoryReport{}, true}, {&failedCommit{}, false}} {
		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, nil))
		u := Updater{Queue: &retryRecorder{}, Reports: Reports{Store: tc.store}}
		if err := u.process(t.Context(), changedReport{}, logger, Job{Kind: "registration"}); err != nil {
			t.Fatal(err)
		}
		var entry map[string]any
		if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
			t.Fatal(err)
		}
		if entry["applied"] != tc.committed || tc.committed && entry["changed"] != true || !tc.committed && entry["changed"] != nil {
			t.Fatal(entry)
		}
	}
}
