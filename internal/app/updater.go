package app

import (
	"context"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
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

type Updater struct {
	Queue                                                          ResultQueue
	Reports                                                        Reports
	Providers                                                      []Provider
	ProbeInterval, PendingInterval, RefreshInterval, RetryInterval time.Duration
}
