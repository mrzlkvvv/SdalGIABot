package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

var ErrReportFormat = errors.New("unrecognized provider report")

const (
	providerStartSpacing = time.Second / 100
	providerTimeout      = 10 * time.Second
	resultLease          = 25 * time.Second
	queueTimeout         = 5 * time.Second
)

type Job struct {
	ID, ClaimID, Provider, Kind string
	SubscriptionID, Subject     string
	Exam                        domain.Exam
	Profile                     domain.Profile
	RequiresSubscription        bool
}

type Provider interface {
	ID() string
	Lookup(context.Context, domain.Profile) (domain.Report, error)
}

type ResultQueue interface {
	ScheduleProbes(ctx context.Context, provider string, nextProbe time.Time) error
	ClaimJob(ctx context.Context, provider string, lease time.Duration) (*Job, error)
	RetryJob(context.Context, Job, time.Time) error
}

type ProviderLeadership interface {
	// WithProviderLeadership выполняет цикл на одном лидере. Цикл проверяет
	// соединение с блокировкой перед планированием и захватом каждого задания.
	WithProviderLeadership(context.Context, string, func(verify func(context.Context) error) error) error
}

type Updater struct {
	Queue         ResultQueue
	Leadership    ProviderLeadership
	Reports       Reports
	Providers     []Provider
	Logger        *slog.Logger
	OnProgress    func()
	RetryInterval time.Duration
}

func (u Updater) Run(intake, work context.Context) error {
	if u.Queue == nil || u.Leadership == nil || u.Reports.Store == nil || len(u.Providers) == 0 {
		return errors.New("updater requires a queue, leadership store, report store and providers")
	}
	if u.RetryInterval <= 0 || u.Reports.ProbeInterval <= 0 || u.Reports.PendingInterval <= 0 || u.Reports.RefreshInterval <= 0 {
		return errors.New("updater intervals must be positive")
	}
	ids := make(map[string]bool)
	for _, provider := range u.Providers {
		id := provider.ID()
		if id == "" || ids[id] {
			return fmt.Errorf("invalid or duplicate provider ID %q", id)
		}
		ids[id] = true
	}
	if u.Logger == nil {
		u.Logger = slog.Default()
	}
	var workers sync.WaitGroup
	for _, provider := range u.Providers {
		workers.Go(func() { u.runProvider(intake, work, provider) })
	}
	workers.Wait()
	return nil
}

func (u Updater) runProvider(intake, work context.Context, provider Provider) {
	logger := u.Logger.With("provider", provider.ID())
	for intake.Err() == nil {
		err := u.Leadership.WithProviderLeadership(intake, provider.ID(), func(verify func(context.Context) error) error {
			return u.dispatch(intake, work, provider, logger, verify)
		})
		if err != nil && intake.Err() == nil {
			logger.Error("provider cycle stopped", "error", err)
		}
		if err == nil && u.OnProgress != nil {
			u.OnProgress()
		}
		if !waitForWork(intake, time.Second) {
			return
		}
	}
}

func (u Updater) dispatch(intake, work context.Context, provider Provider, logger *slog.Logger, verify func(context.Context) error) error {
	nextStart := time.Now().Add(time.Second)
	var nextSchedule time.Time
	for waitForWork(intake, time.Until(nextStart)) {
		now := time.Now()
		if !now.Before(nextSchedule) {
			if err := u.schedule(intake, verify, provider.ID(), now.Add(u.Reports.ProbeInterval)); err != nil {
				return err
			}
			nextSchedule = now.Add(min(u.Reports.ProbeInterval, 5*time.Second))
		}
		job, err := u.claim(intake, verify, provider.ID())
		if err != nil {
			return err
		}
		if intake.Err() != nil {
			return nil
		}
		if u.OnProgress != nil {
			u.OnProgress()
		}
		if job == nil {
			nextStart = time.Now().Add(500 * time.Millisecond)
			continue
		}
		if err := verifyBeforeRequest(intake, verify); err != nil {
			return err
		}
		if err := u.process(work, provider, logger.With("job_id", job.ID), *job); err != nil {
			return err
		}
		nextStart = time.Now().Add(providerStartSpacing)
	}
	return nil
}

func (u Updater) schedule(ctx context.Context, verify func(context.Context) error, provider string, nextProbe time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, queueTimeout)
	defer cancel()
	if err := verify(ctx); err != nil {
		return err
	}
	return u.Queue.ScheduleProbes(ctx, provider, nextProbe)
}

func (u Updater) claim(ctx context.Context, verify func(context.Context) error, provider string) (*Job, error) {
	ctx, cancel := context.WithTimeout(ctx, queueTimeout)
	defer cancel()
	if err := verify(ctx); err != nil {
		return nil, err
	}
	return u.Queue.ClaimJob(ctx, provider, resultLease)
}

func verifyBeforeRequest(ctx context.Context, verify func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := verify(ctx); err != nil {
		return err
	}
	return ctx.Err()
}

func (u Updater) process(work context.Context, provider Provider, logger *slog.Logger, job Job) error {
	lookup, cancelLookup := context.WithTimeout(work, providerTimeout)
	report, err := provider.Lookup(lookup, job.Profile)
	cancelLookup()
	if err == nil {
		ctx, cancel := context.WithTimeout(work, queueTimeout)
		var outcome ReportOutcome
		outcome, err = u.Reports.Record(ctx, job, report)
		cancel()
		if err == nil {
			logger.Info("provider report processed", "applied", outcome.Applied, "changed", outcome.Changed)
			return nil
		}
	}
	delay := u.RetryInterval
	if errors.Is(err, ErrReportFormat) || errors.Is(err, ErrAnnualProgramConflict) {
		delay = u.Reports.PendingInterval
	}
	retryAt := time.Now().Add(delay)
	ctx, cancel := context.WithTimeout(work, queueTimeout)
	defer cancel()
	if retryErr := u.Queue.RetryJob(ctx, job, retryAt); retryErr != nil {
		logger.Error("provider retry failed", "error", err, "retry_error", retryErr, "applied", false)
		return errors.Join(err, retryErr)
	}
	logger.Warn("provider job deferred", "applied", false, "error", err, "retry_at", retryAt)
	return nil
}

func waitForWork(ctx context.Context, delay time.Duration) bool {
	if delay <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}
