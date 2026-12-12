package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/app"
	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

func TestProbeFansOutOnlyForItsSubject(t *testing.T) {
	store := migratedStore(t)
	ctx := t.Context()
	_, err := store.DB.ExecContext(ctx, `
		INSERT INTO users (external_id, service, registered_at, first_name, last_name, region_code, program, registration_code)
		SELECT number, 'telegram', now(), 'Иван', 'Иванов', 54, 11, '1234-5678-9012'
		FROM generate_series(1, 4) AS number;
		INSERT INTO subscriptions (user_id, exam_type, subject, provider, region_code, expires_at)
		SELECT id, 'ege', CASE WHEN external_id = 4 THEN 'math_base' ELSE 'russian' END, 'nimro', 54,
		       ((now() AT TIME ZONE 'UTC') + INTERVAL '1 year') AT TIME ZONE 'UTC'
		FROM users;
		INSERT INTO result_jobs (user_id, provider, subscription_id, kind, available_at)
		SELECT s.user_id, s.provider, s.id, 'probe', now() + u.external_id * INTERVAL '1 second' - INTERVAL '1 minute'
		FROM subscriptions s JOIN users u ON u.id = s.user_id WHERE u.external_id <= 2;
	`)
	if err != nil {
		t.Fatal(err)
	}
	claim := func() app.Job {
		t.Helper()
		job, err := store.ClaimJob(ctx, domain.Nimro, time.Minute)
		if err != nil || job == nil {
			t.Fatalf("claim = %+v, error: %v", job, err)
		}
		return *job
	}
	reports := app.Reports{Store: store, PendingInterval: time.Hour, RefreshInterval: 2 * time.Hour}
	record := func(job app.Job, received time.Time, results ...domain.Result) app.ReportOutcome {
		t.Helper()
		outcome, err := reports.Record(ctx, job, domain.Report{ReceivedAt: received, Results: results})
		if err != nil || !outcome.Applied {
			t.Fatalf("outcome = %+v, error: %v", outcome, err)
		}
		return outcome
	}
	received := time.Date(2026, 12, 31, 17, 0, 0, 0, time.UTC)
	first, second := claim(), claim()
	grade := int16(5)
	outside := domain.Result{Exam: domain.EGE, Subject: "math_base", ProviderSubject: "Математика (базовый уровень)", Grade: &grade}
	if outcome := record(first, received, outside); !outcome.Changed {
		t.Fatal("expected to record a result outside the subscription")
	}
	var jobs int
	if err := store.DB.GetContext(ctx, &jobs, `SELECT count(*) FROM result_jobs WHERE kind = 'check'`); err != nil || jobs != 0 {
		t.Fatalf("another subject triggered %d checks, error: %v", jobs, err)
	}
	if _, err := store.DB.ExecContext(ctx, `
		INSERT INTO result_jobs (user_id, provider, subscription_id, kind)
		VALUES ($1, 'nimro', $2, 'probe')
	`, first.Profile.AccountID, first.SubscriptionID); err != nil {
		t.Fatal(err)
	}
	otherProbe := claim()
	score := uint32(91)
	russian := domain.Result{Exam: domain.EGE, Subject: "russian", ProviderSubject: "Русский язык", Score: &score}
	record(second, received, russian)
	if outcome := record(otherProbe, received.Add(time.Minute), outside); outcome.Changed {
		t.Fatal("identical result triggered another update")
	}
	var valid bool
	if err := store.DB.GetContext(ctx, &valid, `
		SELECT (SELECT count(*) FROM results WHERE year = 2027) = 2
			AND (SELECT count(*) FROM outbox) = 2
			AND (SELECT count(*) FROM result_notifications WHERE year = 2027) = 2
			AND (SELECT count(*) FROM result_jobs WHERE kind = 'check') = 3
			AND (SELECT available_at FROM result_jobs WHERE id = $1) = $2
			AND (SELECT available_at FROM result_jobs WHERE id = $3) = $4
	`, second.ID, received.Add(reports.RefreshInterval),
		otherProbe.ID, received.Add(time.Minute+reports.PendingInterval)); err != nil || !valid {
		t.Fatalf("bulk checks, notifications and retry intervals consistent: %v, error: %v", valid, err)
	}
}

func TestReportRejectsStaleRevisionAndAnnualConflict(t *testing.T) {
	store := migratedStore(t)
	ctx := t.Context()
	_, err := store.DB.ExecContext(ctx, `
		INSERT INTO users (external_id, service, registered_at, first_name, last_name, region_code, program, passport_number)
		VALUES (1, 'telegram', now(), 'Иван', 'Иванов', 54, 9, '000001');
		INSERT INTO result_jobs (user_id, provider, kind, registration_program)
		SELECT id, 'nimro', 'registration', program FROM users;
		INSERT INTO annual_programs (user_id, year, program)
		SELECT id, 2027, 11 FROM users;
	`)
	if err != nil {
		t.Fatal(err)
	}
	job, err := store.ClaimJob(ctx, domain.Nimro, time.Minute)
	if err != nil || job == nil {
		t.Fatalf("claim = %+v, error: %v", job, err)
	}
	score, grade := uint32(28), int16(4)
	report := domain.Report{
		ReceivedAt: time.Date(2026, 12, 31, 17, 0, 0, 0, time.UTC),
		Results:    []domain.Result{{Exam: domain.OGE, Subject: "russian", ProviderSubject: "Русский язык", Score: &score, Grade: &grade}},
	}
	reports := app.Reports{Store: store, ProbeInterval: time.Hour}
	if outcome, err := reports.Record(ctx, *job, report); !errors.Is(err, app.ErrAnnualProgramConflict) || outcome.Applied {
		t.Fatalf("annual conflict outcome = %+v, error: %v", outcome, err)
	}
	if _, err := store.DB.ExecContext(ctx, `UPDATE users SET profile_revision = profile_revision + 1`); err != nil {
		t.Fatal(err)
	}
	report.ReceivedAt = report.ReceivedAt.Add(-time.Hour)
	if outcome, err := reports.Record(ctx, *job, report); err != nil || outcome.Applied {
		t.Fatalf("stale revision outcome = %+v, error: %v", outcome, err)
	}
	var untouched bool
	if err := store.DB.GetContext(ctx, &untouched, `
		SELECT (SELECT program FROM annual_programs) = 11
			AND (SELECT last_checked_at FROM users) IS NULL
			AND NOT EXISTS (SELECT FROM results)
			AND NOT EXISTS (SELECT FROM outbox)
			AND EXISTS (SELECT FROM result_jobs)
	`); err != nil || !untouched {
		t.Fatalf("history preserved: %v, error: %v", untouched, err)
	}
}
