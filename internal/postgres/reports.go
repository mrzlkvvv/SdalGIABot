package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/mrzlkvvv/SdalGIABot/internal/app"
	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

var _ app.ReportStore = (*Store)(nil)

var errExpiredReport = errors.New("report lease or subscription expired during transaction")

type reportTx struct {
	ctx        context.Context
	tx         *sqlx.Tx
	job        app.Job
	year       int
	receivedAt time.Time
	hasAnnual  bool
}

func (s *Store) ForCurrentJob(ctx context.Context, job app.Job, receivedAt time.Time, apply func(app.Job, app.ReportTx) error) (bool, error) {
	if job.Provider != domain.Nimro {
		return false, fmt.Errorf("no report store for provider %q", job.Provider)
	}
	if receivedAt.IsZero() {
		return false, errors.New("report reception time is required")
	}
	var applied bool
	err := s.InTransaction(ctx, func(tx *sqlx.Tx) error {
		var lastChecked sql.NullTime
		err := tx.GetContext(ctx, &lastChecked, `
			SELECT u.last_checked_at
			FROM users u
			WHERE u.id = $1 AND u.profile_revision = $2 AND u.program = $3 AND u.region_code = $4
				AND EXISTS (SELECT FROM nimro_ready_users ready WHERE ready.id = u.id)
			FOR NO KEY UPDATE OF u
		`, job.Profile.AccountID, job.Profile.Revision, job.Profile.Program, job.Profile.Region)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && lastChecked.Valid && receivedAt.Before(lastChecked.Time)) {
			return nil
		}
		if err != nil {
			return err
		}
		deadline, err := lockReportJob(ctx, tx, &job)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		year, err := domain.ResultYear(job.Profile.Region, receivedAt)
		if err != nil {
			return err
		}
		report := &reportTx{ctx: ctx, tx: tx, job: job, year: year, receivedAt: receivedAt}
		if err := apply(job, report); err != nil {
			return err
		}
		var current bool
		if err := tx.GetContext(ctx, &current, `SELECT clock_timestamp() < $1`, deadline); err != nil {
			return err
		}
		if !current {
			return errExpiredReport
		}
		applied = true
		return nil
	})
	if errors.Is(err, errExpiredReport) {
		return false, nil
	}
	return applied && err == nil, err
}

func lockReportJob(ctx context.Context, tx *sqlx.Tx, job *app.Job) (time.Time, error) {
	var deadline time.Time
	err := tx.QueryRowxContext(ctx, `
		SELECT j.kind, LEAST(j.claimed_until, sub.expires_at, active.expires_at)
		FROM result_jobs j
		LEFT JOIN nimro_ready_subscriptions sub ON sub.id = j.subscription_id
		LEFT JOIN LATERAL (
			SELECT max(expires_at) AS expires_at
			FROM nimro_ready_subscriptions
			WHERE user_id = j.user_id AND provider = j.provider
		) active ON j.requires_subscription
		WHERE j.id = $1 AND j.claim_id = $2 AND j.claimed_until > clock_timestamp()
			AND j.user_id = $3 AND j.provider = $4
			AND j.subscription_id IS NOT DISTINCT FROM NULLIF($5, '')::uuid
			AND (
				(sub.exam_type = $6 AND sub.subject = $7 AND sub.expires_at > clock_timestamp())
				OR (j.kind = 'registration' AND j.registration_program = $8
					AND (NOT j.requires_subscription OR active.expires_at > clock_timestamp()))
			)
		FOR UPDATE OF j
	`, job.ID, job.ClaimID, job.Profile.AccountID, job.Provider, job.SubscriptionID,
		job.Exam, job.Subject, job.Profile.Program).Scan(&job.Kind, &deadline)
	return deadline, err
}

func (r *reportTx) ResultYear() int { return r.year }

func (r *reportTx) SaveResult(result domain.Result) (bool, error) {
	if !r.hasAnnual {
		if err := r.ensureAnnualProgram(); err != nil {
			return false, err
		}
		r.hasAnnual = true
	}
	update, err := r.tx.ExecContext(r.ctx, `
		INSERT INTO results (user_id, year, program, exam_type, subject, provider_subject, score, grade, passed, received_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (user_id, year, exam_type, subject) DO UPDATE
		SET provider_subject = EXCLUDED.provider_subject, score = EXCLUDED.score,
		    grade = EXCLUDED.grade, passed = EXCLUDED.passed, received_at = EXCLUDED.received_at
		WHERE (results.provider_subject, results.score, results.grade, results.passed) IS DISTINCT FROM
		      (EXCLUDED.provider_subject, EXCLUDED.score, EXCLUDED.grade, EXCLUDED.passed)
	`, r.job.Profile.AccountID, r.year, r.job.Profile.Program, result.Exam, result.Subject,
		result.ProviderSubject, result.Score, result.Grade, result.Passed, r.receivedAt)
	if err != nil {
		return false, err
	}
	count, err := update.RowsAffected()
	return count > 0, err
}

func (r *reportTx) ensureAnnualProgram() error {
	_, err := r.tx.ExecContext(r.ctx, `
		INSERT INTO annual_programs (user_id, year, program)
		VALUES ($1, $2, $3) ON CONFLICT (user_id, year) DO NOTHING
	`, r.job.Profile.AccountID, r.year, r.job.Profile.Program)
	if err != nil {
		return err
	}
	var program domain.Program
	if err := r.tx.GetContext(r.ctx, &program, `
		SELECT program FROM annual_programs WHERE user_id = $1 AND year = $2
	`, r.job.Profile.AccountID, r.year); err != nil {
		return err
	}
	if program != r.job.Profile.Program {
		return fmt.Errorf("%w: %d", app.ErrAnnualProgramConflict, r.year)
	}
	return nil
}

func (r *reportTx) RemoveSubscription(key app.ResultKey) error {
	_, err := r.tx.ExecContext(r.ctx, `
		DELETE FROM subscriptions WHERE user_id = $1 AND exam_type = $2 AND subject = $3
			AND provider = $4 AND region_code = $5
	`, r.job.Profile.AccountID, key.Exam, key.Subject, r.job.Provider, r.job.Profile.Region)
	return err
}

func (r *reportTx) CreateNotification(keys []app.ResultKey) (string, error) {
	data, err := json.Marshal(keys)
	if err != nil {
		return "", err
	}
	var id string
	err = r.tx.GetContext(r.ctx, &id, `
		INSERT INTO result_notifications (user_id, year, result_keys)
		VALUES ($1, $2, $3::jsonb) RETURNING id
	`, r.job.Profile.AccountID, r.year, data)
	return id, err
}

func (r *reportTx) Reply(message app.Message) error {
	return enqueueMessage(r.ctx, r.tx, r.job.Profile.AccountID, message)
}

func (r *reportTx) Finish(next time.Time, fanout bool) error {
	if fanout {
		if err := r.scheduleChecks(); err != nil {
			return err
		}
	}
	if r.job.Kind == "registration" {
		if _, err := r.tx.ExecContext(r.ctx, `
			UPDATE subscriptions SET next_attempt_at = GREATEST(next_attempt_at, $3)
			WHERE user_id = $1 AND provider = $2
		`, r.job.Profile.AccountID, r.job.Provider, next); err != nil {
			return err
		}
	}
	if r.job.Kind == "registration" || next.IsZero() {
		if _, err := r.tx.ExecContext(r.ctx, `DELETE FROM result_jobs WHERE id = $1`, r.job.ID); err != nil {
			return err
		}
	} else {
		if _, err := r.tx.ExecContext(r.ctx, `
			UPDATE result_jobs
			SET kind = 'check', available_at = $2, claim_id = NULL, claimed_until = NULL
			WHERE id = $1
		`, r.job.ID, next); err != nil {
			return err
		}
	}
	_, err := r.tx.ExecContext(r.ctx, `
		UPDATE users SET last_checked_at = $2 WHERE id = $1
	`, r.job.Profile.AccountID, r.receivedAt)
	return err
}

func (r *reportTx) scheduleChecks() error {
	_, err := r.tx.ExecContext(r.ctx, `
		INSERT INTO result_jobs (user_id, provider, subscription_id, kind, available_at)
		SELECT user_id, provider, id, 'check', GREATEST(clock_timestamp(), next_attempt_at)
		FROM nimro_ready_subscriptions
		WHERE provider = $1 AND exam_type = $2 AND region_code = $3 AND subject = $4 AND user_id <> $5
			AND expires_at > clock_timestamp()
		ORDER BY id
		ON CONFLICT (subscription_id) DO UPDATE SET kind = 'check' WHERE result_jobs.kind = 'probe'
	`, r.job.Provider, r.job.Exam, r.job.Profile.Region, r.job.Subject, r.job.Profile.AccountID)
	return err
}
