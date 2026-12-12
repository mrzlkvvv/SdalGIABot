package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/mrzlkvvv/SdalGIABot/internal/app"
	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

var _ app.ResultQueue = (*Store)(nil)

func (s *Store) ScheduleProbes(ctx context.Context, provider string, nextProbe time.Time) error {
	if provider != domain.Nimro {
		return fmt.Errorf("no result queue for provider %q", provider)
	}
	return s.InTransaction(ctx, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO probe_groups (provider, exam_type, region_code, subject)
			SELECT DISTINCT provider, exam_type, region_code, subject
			FROM nimro_ready_subscriptions
			WHERE provider = $1
			ORDER BY provider, exam_type, region_code, subject
			ON CONFLICT DO NOTHING
		`, provider); err != nil {
			return fmt.Errorf("ensure probe groups: %w", err)
		}
		_, err := tx.ExecContext(ctx, `
			WITH due AS (
				SELECT provider, exam_type, region_code, subject
				FROM probe_groups
				WHERE provider = $1 AND next_probe_at <= CURRENT_TIMESTAMP
				FOR UPDATE SKIP LOCKED
			), samples AS (
				SELECT d.provider, d.exam_type, d.region_code, d.subject, sub.id, sub.user_id
				FROM due d
				CROSS JOIN LATERAL (
					SELECT sub.id, sub.user_id
					FROM nimro_ready_subscriptions sub
					WHERE (sub.provider, sub.exam_type, sub.region_code, sub.subject) =
					      (d.provider, d.exam_type, d.region_code, d.subject)
						AND sub.next_attempt_at <= CURRENT_TIMESTAMP
						AND NOT EXISTS (SELECT FROM result_jobs j WHERE j.subscription_id = sub.id)
						AND NOT EXISTS (
							SELECT FROM result_jobs initial
							WHERE initial.user_id = sub.user_id AND initial.kind = 'registration'
						)
					ORDER BY random()
					LIMIT 2
				) sub
			), queued AS (
				INSERT INTO result_jobs (user_id, provider, subscription_id, kind)
				SELECT user_id, provider, id, 'probe' FROM samples
				ON CONFLICT (subscription_id) DO NOTHING
				RETURNING subscription_id
			)
			UPDATE probe_groups g
			SET next_probe_at = $2
			WHERE EXISTS (
				SELECT FROM samples s JOIN queued q ON q.subscription_id = s.id
				WHERE (s.provider, s.exam_type, s.region_code, s.subject) =
				      (g.provider, g.exam_type, g.region_code, g.subject)
			)
		`, provider, nextProbe)
		return err
	})
}

func (s *Store) ClaimJob(ctx context.Context, provider string, lease time.Duration) (*app.Job, error) {
	if provider != domain.Nimro {
		return nil, fmt.Errorf("no result queue for provider %q", provider)
	}
	if lease < time.Microsecond {
		return nil, errors.New("result lease must be at least one microsecond")
	}
	var job app.Job
	err := s.DB.QueryRowxContext(ctx, `
		WITH ready AS (
			SELECT j.id, u.id AS account_id, u.profile_revision, u.program, u.region_code,
			       u.first_name, u.last_name, u.patronymic, u.passport_number, u.registration_code,
			       sub.exam_type, sub.subject
			FROM result_jobs j
			JOIN nimro_ready_users u ON u.id = j.user_id
			LEFT JOIN nimro_ready_subscriptions sub ON sub.id = j.subscription_id
			WHERE j.provider = $1 AND j.available_at <= CURRENT_TIMESTAMP
				AND (j.claimed_until IS NULL OR j.claimed_until <= CURRENT_TIMESTAMP)
				AND ((sub.id IS NOT NULL AND sub.next_attempt_at <= CURRENT_TIMESTAMP
					AND NOT EXISTS (
						SELECT FROM result_jobs initial
						WHERE initial.user_id = j.user_id AND initial.kind = 'registration'
					)) OR (
					j.kind = 'registration' AND j.registration_program = u.program
					AND (NOT j.requires_subscription OR EXISTS (
						SELECT FROM nimro_ready_subscriptions active WHERE active.user_id = u.id
					))
				))
			ORDER BY (j.kind = 'registration') DESC, j.available_at, j.id
			LIMIT 1
			FOR UPDATE OF j SKIP LOCKED
		)
		UPDATE result_jobs j
		SET claim_id = gen_random_uuid(), claimed_until = clock_timestamp() + make_interval(secs => $2)
		FROM ready WHERE j.id = ready.id
		RETURNING j.id, j.claim_id, j.provider, j.kind, j.requires_subscription,
		          COALESCE(j.subscription_id::text, ''), COALESCE(ready.exam_type, ''), COALESCE(ready.subject, ''),
		          ready.account_id, ready.profile_revision, ready.program, ready.region_code,
		          ready.first_name, ready.last_name, COALESCE(ready.patronymic, ''),
		          COALESCE(ready.passport_number, ''), COALESCE(ready.registration_code, '')
	`, provider, lease.Seconds()).Scan(&job.ID, &job.ClaimID, &job.Provider, &job.Kind, &job.RequiresSubscription,
		&job.SubscriptionID, &job.Exam, &job.Subject, &job.Profile.AccountID, &job.Profile.Revision,
		&job.Profile.Program, &job.Profile.Region, &job.Profile.FirstName, &job.Profile.LastName,
		&job.Profile.Patronymic, &job.Profile.PassportNumber, &job.Profile.RegistrationCode)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &job, nil
}

func (s *Store) RetryJob(ctx context.Context, job app.Job, next time.Time) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE result_jobs j
		SET available_at = $3, claim_id = NULL, claimed_until = NULL
		FROM users u
		WHERE j.id = $1 AND j.claim_id = $2 AND j.claimed_until > clock_timestamp()
			AND u.id = j.user_id AND u.profile_revision = $4
	`, job.ID, job.ClaimID, next, job.Profile.Revision)
	return err
}
