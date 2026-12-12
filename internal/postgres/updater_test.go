package postgres

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/app"
	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

type testProvider struct {
	called chan time.Time
}

func (testProvider) ID() string { return domain.Nimro }
func (p testProvider) Lookup(_ context.Context, profile domain.Profile) (domain.Report, error) {
	p.called <- time.Now()
	score := uint32(19)
	grade := int16(4)
	result := domain.Result{Exam: profile.Program.MainExam(), Subject: "russian", ProviderSubject: "Русский язык", Score: &score}
	if profile.Program == domain.Grade9 {
		result.Grade = &grade
	}
	return domain.Report{ReceivedAt: time.Now(), Results: []domain.Result{result}}, nil
}

func TestUpdaterProcessesRegistrationWithProviderAndPostgres(t *testing.T) {
	store := migratedStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	_, err := store.DB.ExecContext(ctx, `
		INSERT INTO users (external_id, service, registered_at, first_name, last_name, region_code, program, passport_number, registration_code)
		VALUES
			(1, 'telegram', now(), 'Иван', 'Иванов', 54, 9, '000001', NULL),
			(2, 'telegram', now(), 'Иван', 'Иванов', 54, 11, NULL, '1234-5678-9012');
		INSERT INTO result_jobs (user_id, provider, kind, registration_program)
		SELECT id, 'nimro', 'registration', program FROM users;
	`)
	if err != nil {
		t.Fatal(err)
	}
	provider := testProvider{called: make(chan time.Time, 2)}
	updater := app.Updater{
		Queue: store, Leadership: store,
		Reports:   app.Reports{Store: store, ProbeInterval: time.Hour, PendingInterval: time.Minute, RefreshInterval: time.Hour},
		Providers: []app.Provider{provider}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		RetryInterval: time.Minute,
	}
	intake, stop := context.WithCancel(ctx)
	started := time.Now()
	done := make(chan error, 1)
	go func() { done <- updater.Run(intake, ctx) }()
	defer func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()

	first := waitForCall(ctx, t, provider.called)
	second := waitForCall(ctx, t, provider.called)
	if first.Sub(started) < time.Second || second.Sub(first) < 10*time.Millisecond {
		t.Fatalf("provider calls started too soon: first after %v, second after %v", first.Sub(started), second.Sub(first))
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var recorded bool
		err := store.DB.GetContext(ctx, &recorded, `
			SELECT (SELECT count(*) FROM results) = 2 AND (SELECT count(*) FROM outbox) = 2
				AND NOT EXISTS (SELECT FROM result_jobs)
		`)
		if err != nil {
			t.Fatal(err)
		}
		if recorded {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("updater did not commit both results")
		case <-ticker.C:
		}
	}
}

func waitForCall(ctx context.Context, t *testing.T, calls <-chan time.Time) time.Time {
	t.Helper()
	select {
	case called := <-calls:
		return called
	case <-ctx.Done():
		t.Fatal("updater did not start provider lookup")
		return time.Time{}
	}
}
