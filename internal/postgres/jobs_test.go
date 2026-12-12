package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/app"
	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

func TestResultQueueSchedulesAndClaimsReadyJobs(t *testing.T) {
	store := migratedStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	_, err := store.DB.ExecContext(ctx, `
		INSERT INTO users (external_id, service, registered_at, first_name, last_name, region_code, program, passport_number)
		SELECT number, 'telegram', now(), 'Иван', 'Иванов', 54, 9, CASE WHEN number <> 5 THEN '000001' END
		FROM generate_series(1, 6) AS number;
		INSERT INTO subscriptions (user_id, exam_type, subject, provider, region_code, created_at, expires_at)
		SELECT id, 'oge', CASE WHEN external_id = 5 THEN 'physics' ELSE 'russian' END, 'nimro', 54,
		       created, ((created AT TIME ZONE 'UTC') + INTERVAL '1 year') AT TIME ZONE 'UTC'
		FROM (
			SELECT id, external_id, CASE WHEN external_id = 4 THEN now() - INTERVAL '2 years' ELSE now() END AS created
			FROM users WHERE external_id <= 5
		) fixtures;
		INSERT INTO result_jobs (user_id, provider, kind, registration_program, requires_subscription)
		SELECT id, 'nimro', 'registration', program, external_id = 6 FROM users WHERE external_id IN (1, 6);
		INSERT INTO result_jobs (user_id, provider, subscription_id, kind, available_at)
		SELECT s.user_id, s.provider, s.id, 'probe', now() - INTERVAL '1 day'
		FROM subscriptions s JOIN users u ON u.id = s.user_id WHERE u.external_id IN (4, 5);
	`)
	if err != nil {
		t.Fatal(err)
	}

	nextProbe := time.Now().Add(time.Hour).Truncate(time.Microsecond)
	scheduled := make(chan error, 2)
	for range 2 {
		go func() { scheduled <- store.ScheduleProbes(ctx, domain.Nimro, nextProbe) }()
	}
	if err := errors.Join(<-scheduled, <-scheduled); err != nil {
		t.Fatal(err)
	}
	var next time.Time
	if err := store.DB.GetContext(ctx, &next, "SELECT next_probe_at FROM probe_groups WHERE subject = 'russian'"); err != nil {
		t.Fatal(err)
	}
	if !next.Equal(nextProbe) {
		t.Fatalf("next probe = %v, want %v", next, nextProbe)
	}

	claim := func() *app.Job {
		t.Helper()
		job, err := store.ClaimJob(ctx, domain.Nimro, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return job
	}
	priority := claim()
	if priority == nil || priority.Kind != "registration" || priority.RequiresSubscription ||
		priority.Profile.Program != domain.Grade9 || priority.Profile.PassportNumber != "000001" {
		t.Fatalf("unexpected priority job: %+v", priority)
	}
	first, second := claim(), claim()
	if first == nil || second == nil || first.Profile.AccountID == second.Profile.AccountID ||
		first.Kind != "probe" || second.Kind != "probe" || first.Subject != "russian" || second.Subject != "russian" {
		t.Fatalf("unexpected probe jobs: %+v, %+v", first, second)
	}
	if extra := claim(); extra != nil {
		t.Fatalf("unexpected extra job: %+v", extra)
	}
	if _, err := store.DB.ExecContext(ctx, "UPDATE result_jobs SET claimed_until = now() WHERE id = $1", first.ID); err != nil {
		t.Fatal(err)
	}
	recovered := claim()
	if recovered == nil || recovered.ID != first.ID || recovered.ClaimID == first.ClaimID {
		t.Fatalf("unexpected recovered claim: %+v", recovered)
	}
	if err := store.RetryJob(ctx, *first, time.Now()); err != nil {
		t.Fatal(err)
	}
	if stale := claim(); stale != nil {
		t.Fatalf("stale worker released current claim: %+v", stale)
	}
	if err := store.RetryJob(ctx, *recovered, time.Now()); err != nil {
		t.Fatal(err)
	}
	if next := claim(); next == nil || next.ID != recovered.ID || next.ClaimID == recovered.ClaimID {
		t.Fatalf("retry was not available: %+v", next)
	}
}

func TestRegistrationRetryPrecedesSubjectChecks(t *testing.T) {
	store := migratedStore(t)
	ctx := t.Context()
	_, err := store.DB.ExecContext(ctx, `
		INSERT INTO users (external_id, service, registered_at, first_name, last_name, region_code, program, passport_number)
		VALUES (1, 'telegram', now(), 'Иван', 'Иванов', 54, 9, '000001');
		INSERT INTO subscriptions (user_id, exam_type, subject, provider, region_code, expires_at)
		SELECT id, 'oge', 'physics', 'nimro', 54, ((now() AT TIME ZONE 'UTC') + INTERVAL '1 year') AT TIME ZONE 'UTC' FROM users;
		INSERT INTO result_jobs (user_id, provider, kind, registration_program)
		SELECT id, 'nimro', 'registration', program FROM users;
	`)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ScheduleProbes(ctx, domain.Nimro, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	job, err := store.ClaimJob(ctx, domain.Nimro, time.Minute)
	if err != nil || job == nil || job.Kind != "registration" {
		t.Fatal(job, err)
	}
	if err := store.RetryJob(ctx, *job, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.ExecContext(ctx, `
		INSERT INTO result_jobs (user_id, provider, kind, subscription_id)
		SELECT user_id, provider, 'check', id FROM subscriptions
	`); err != nil {
		t.Fatal(err)
	}
	if next, err := store.ClaimJob(ctx, domain.Nimro, time.Minute); err != nil || next != nil {
		t.Fatal(next, err)
	}
}
