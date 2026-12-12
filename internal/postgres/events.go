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

var _ app.EventStore = (*Store)(nil)

type eventTx struct {
	ctx       context.Context
	tx        *sqlx.Tx
	accountID string
}

func (s *Store) Once(ctx context.Context, sender app.Address, id string, handle func(app.EventTx) error) error {
	return s.once(ctx, sender, id, true, handle)
}

func (s *Store) OnceExisting(ctx context.Context, sender app.Address, id string, handle func(app.EventTx) error) error {
	return s.once(ctx, sender, id, false, handle)
}

func (s *Store) once(ctx context.Context, sender app.Address, id string, create bool, handle func(app.EventTx) error) error {
	if sender.Service == "" || id == "" {
		return errors.New("inbound event requires a service and event ID")
	}
	return s.InTransaction(ctx, func(tx *sqlx.Tx) error {
		var accountID string
		lock := `SELECT id FROM users WHERE service = $1 AND external_id = $2 FOR UPDATE`
		if create {
			lock = `
			INSERT INTO users (service, external_id) VALUES ($1, $2)
			ON CONFLICT (service, external_id) DO UPDATE SET external_id = EXCLUDED.external_id
			RETURNING id
		`
		}
		err := tx.GetContext(ctx, &accountID, lock, sender.Service, sender.ExternalID)
		if !create && errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("lock sender account: %w", err)
		}
		event, err := tx.ExecContext(ctx, `
			INSERT INTO inbound_events (user_id, event_id) VALUES ($1, $2)
			ON CONFLICT DO NOTHING
		`, accountID, id)
		if err != nil {
			return fmt.Errorf("insert inbound event: %w", err)
		}
		count, err := event.RowsAffected()
		if err != nil || count == 0 {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO registrations (user_id) VALUES ($1) ON CONFLICT DO NOTHING
		`, accountID); err != nil {
			return fmt.Errorf("ensure registration: %w", err)
		}
		return handle(eventTx{ctx: ctx, tx: tx, accountID: accountID})
	})
}

func (e eventTx) Registration() (app.Registration, error) {
	var state app.Registration
	var draft []byte
	err := e.tx.QueryRowxContext(e.ctx, `
		SELECT step, COALESCE(subject_menu::text, ''), editing_subjects,
		       COALESCE(transfer_code, ''), COALESCE(r.program, u.program, 0), to_json(CASE WHEN step = 'complete' THEN COALESCE(confirmed_subjects, '{}') ELSE subject_draft END),
		       COALESCE(region_code, 0), COALESCE(last_name, ''), COALESCE(first_name, ''),
		       COALESCE(patronymic, ''), COALESCE(passport_number, ''), COALESCE(registration_code, ''),
		       COALESCE(deletion_token::text, ''), profile_revision, last_checked_at IS NOT NULL,
		       EXISTS (SELECT FROM nimro_ready_subscriptions active WHERE active.user_id = u.id),
		       EXISTS (SELECT FROM annual_programs ap WHERE ap.user_id = u.id AND ap.program = 9
		               AND ap.year = EXTRACT(YEAR FROM clock_timestamp() AT TIME ZONE 'Asia/Novosibirsk'))
		FROM registrations r JOIN users u ON u.id = r.user_id
		WHERE user_id = $1
	`, e.accountID).Scan(&state.Step, &state.MenuID, &state.EditingSubjects, &state.TransferCode,
		&state.Program, &draft, &state.Profile.Region, &state.Profile.LastName, &state.Profile.FirstName,
		&state.Profile.Patronymic, &state.Profile.PassportNumber, &state.Profile.RegistrationCode, &state.DeletionToken, &state.Profile.Revision, &state.Checked, &state.Active, &state.HasCurrentOGE)
	if err != nil {
		return app.Registration{}, err
	}
	if err := json.Unmarshal(draft, &state.Subjects); err != nil {
		return app.Registration{}, err
	}
	return state, nil
}

func (e eventTx) CompleteRegistration(subjects []string, automatic domain.Exam) error {
	var program domain.Program
	var region int16
	var startedAt time.Time
	err := e.tx.QueryRowxContext(e.ctx, `
		UPDATE users u
		SET registered_at = COALESCE(u.registered_at, CURRENT_TIMESTAMP), program = r.program,
		    passport_number = CASE WHEN r.transfer_code IS NULL THEN u.passport_number END,
		    registration_code = COALESCE(r.transfer_code, u.registration_code),
		    profile_revision = u.profile_revision + CASE WHEN r.transfer_code IS NULL THEN 0 ELSE 1 END,
		    last_checked_at = NULL
		FROM registrations r
		WHERE r.user_id = u.id AND u.id = $1 AND (
			    (u.registered_at IS NULL AND r.transfer_code IS NULL)
			    OR (u.registered_at IS NOT NULL AND u.program = 9 AND r.program = 11 AND r.transfer_code IS NOT NULL)
			)
			AND r.step = 'subjects' AND NOT r.editing_subjects
		RETURNING u.program, COALESCE(u.region_code, 0), CURRENT_TIMESTAMP
	`, e.accountID).Scan(&program, &region, &startedAt)
	if err != nil {
		return fmt.Errorf("complete registration: %w", err)
	}
	provider, ok := domain.ProviderFor(region, program)
	if !ok {
		return fmt.Errorf("no provider for region %d and program %d", region, program)
	}
	if _, err := e.tx.ExecContext(e.ctx, `
		UPDATE registrations
		SET step = 'complete', program = NULL, subject_menu = NULL, transfer_code = NULL,
		    subject_draft = '{}', confirmed_subjects = $2
		WHERE user_id = $1
	`, e.accountID, subjects); err != nil {
		return err
	}
	if program == domain.Grade11 {
		if _, err := e.tx.ExecContext(e.ctx, `
			DELETE FROM subscriptions WHERE user_id = $1 AND exam_type IN ('oge', 'final_interview')
		`, e.accountID); err != nil {
			return err
		}
	}
	if _, err := e.tx.ExecContext(e.ctx, `
		INSERT INTO subscriptions (user_id, exam_type, subject, provider, region_code, expires_at)
		SELECT $1, exam, subject, $4, $5, $8
		FROM (
			SELECT $2::text AS exam, unnest($3::text[]) AS subject
			UNION
			SELECT $6::text, $7::text
		) selections
	`, e.accountID, program.MainExam(), subjects, provider, region,
		automatic, automatic.AutomaticSubject(), domain.SubscriptionExpiry(startedAt)); err != nil {
		return fmt.Errorf("create registration subscriptions: %w", err)
	}
	_, err = e.tx.ExecContext(e.ctx, `
		INSERT INTO result_jobs (user_id, provider, kind, registration_program)
		VALUES ($1, $2, 'registration', $3)
		ON CONFLICT (user_id) WHERE kind = 'registration' DO UPDATE
		SET registration_program = EXCLUDED.registration_program, provider = EXCLUDED.provider,
		    claim_id = NULL, claimed_until = NULL, available_at = now(), requires_subscription = FALSE
	`, e.accountID, provider, program)
	return err
}

func (e eventTx) UpdateSubjects(program domain.Program, region int16, subjects []string) error {
	provider, ok := domain.ProviderFor(region, program)
	if !ok {
		return fmt.Errorf("no provider for region %d and program %d", region, program)
	}
	var startedAt time.Time
	if err := e.tx.GetContext(e.ctx, &startedAt, "SELECT CURRENT_TIMESTAMP"); err != nil {
		return err
	}
	exam := program.MainExam()
	if _, err := e.tx.ExecContext(e.ctx, `
		DELETE FROM subscriptions WHERE user_id = $1 AND exam_type = $2 AND NOT (subject = ANY($3::text[]))
	`, e.accountID, exam, subjects); err != nil {
		return err
	}

	// Сравниваем с прежним выбором, чтобы не восстановить завершённые подписки.
	if _, err := e.tx.ExecContext(e.ctx, `
		INSERT INTO subscriptions (user_id, exam_type, subject, provider, region_code, expires_at)
		SELECT r.user_id, $2, selected.subject, $4, $5, $6
		FROM registrations r CROSS JOIN unnest($3::text[]) AS selected(subject)
		WHERE r.user_id = $1 AND NOT (selected.subject = ANY(r.confirmed_subjects))
	`, e.accountID, exam, subjects, provider, region, domain.SubscriptionExpiry(startedAt)); err != nil {
		return err
	}
	_, err := e.tx.ExecContext(e.ctx, `
		UPDATE registrations SET step = 'complete', program = NULL, subject_menu = NULL,
		subject_draft = '{}', editing_subjects = FALSE, confirmed_subjects = $2 WHERE user_id = $1
	`, e.accountID, subjects)
	return err
}

func (e eventTx) Reply(message app.Message) error {
	return enqueueMessage(e.ctx, e.tx, e.accountID, message)
}

func (e eventTx) SaveRegistration(s app.Registration) (app.Registration, error) {
	p := s.Profile
	_, err := e.tx.ExecContext(e.ctx, `
		UPDATE users SET region_code = NULLIF($2::smallint, 0),
		    last_name = NULLIF($3, ''), first_name = NULLIF($4, ''), patronymic = NULLIF($5, ''),
		    passport_number = NULLIF($6, ''), registration_code = NULLIF($7, '')
		WHERE id = $1 AND registered_at IS NULL
	`, e.accountID, p.Region, p.LastName, p.FirstName, p.Patronymic, p.PassportNumber, p.RegistrationCode)
	if err != nil {
		return s, err
	}
	err = e.tx.GetContext(e.ctx, &s.MenuID, `
		UPDATE registrations SET step = $2, program = NULLIF($3::smallint, 0), subject_draft = $4, editing_subjects = $7, transfer_code = NULLIF($6, ''),
		    subject_menu = CASE WHEN $2 = 'subjects' THEN COALESCE(NULLIF($5, '')::uuid, gen_random_uuid()) END
		WHERE user_id = $1 RETURNING COALESCE(subject_menu::text, '')
	`, e.accountID, s.Step, s.Program, s.Subjects, s.MenuID, s.TransferCode, s.EditingSubjects)
	return s, err
}

func (e eventTx) ResultYears() ([]int, error) {
	var years []int
	err := e.tx.SelectContext(e.ctx, &years, `
 SELECT DISTINCT year FROM results WHERE user_id = $1 ORDER BY year DESC
 `, e.accountID)
	return years, err
}

func (e eventTx) Results(notification string, year int) ([]app.ResultRow, error) {
	var rows []app.ResultRow
	err := e.tx.SelectContext(e.ctx, &rows, `
		SELECT r.year, r.exam_type AS exam, r.provider_subject AS name, r.score, r.grade, r.passed
		FROM results r
		WHERE r.user_id = $1 AND ($3::integer = 0 OR r.year = $3) AND ($2 = '' OR EXISTS (
			SELECT FROM result_notifications n
			WHERE n.user_id = r.user_id AND n.id::text = $2 AND n.year = r.year
			  AND n.result_keys @> jsonb_build_array(jsonb_build_object('exam_type', r.exam_type, 'subject', r.subject))
		))
		ORDER BY received_at DESC, year DESC, provider_subject
		LIMIT CASE WHEN $2 = '' AND $3 = 0 THEN 5 END
	`, e.accountID, notification, year)
	return rows, err
}

func (e eventTx) UpdateProfile(p domain.Profile) error {
	result, err := e.tx.ExecContext(e.ctx, `
		UPDATE users SET region_code = NULLIF($2::smallint, 0), last_name = NULLIF($3, ''),
		    first_name = NULLIF($4, ''), patronymic = NULLIF($5, ''),
		    passport_number = NULLIF($6, ''), registration_code = NULLIF($7, ''),
		    profile_revision = profile_revision + 1, last_checked_at = NULL
		WHERE id = $1 AND registered_at IS NOT NULL AND
		    (COALESCE(region_code, 0), COALESCE(last_name, ''), COALESCE(first_name, ''),
		     COALESCE(patronymic, ''), COALESCE(passport_number, ''), COALESCE(registration_code, ''))
		    IS DISTINCT FROM ($2, $3, $4, $5, $6, $7)
	`, e.accountID, p.Region, p.LastName, p.FirstName, p.Patronymic, p.PassportNumber, p.RegistrationCode)
	if err != nil {
		return err
	}
	if changed, err := result.RowsAffected(); err != nil || changed == 0 {
		return err
	}
	if _, err := e.tx.ExecContext(e.ctx, `
		DELETE FROM result_jobs WHERE user_id = $1 AND kind = 'registration'
	`, e.accountID); err != nil {
		return err
	}
	_, err = e.tx.ExecContext(e.ctx, `
		INSERT INTO result_jobs (user_id, provider, kind, registration_program, requires_subscription)
		SELECT u.id, s.provider, 'registration', u.program, TRUE
		FROM users u JOIN nimro_ready_subscriptions s ON s.user_id = u.id
		WHERE u.id = $1 LIMIT 1
	`, e.accountID)
	return err
}

func (e eventTx) SetDeletionPending(pending bool) (string, error) {
	var token string
	err := e.tx.GetContext(e.ctx, &token, `
		UPDATE users SET deletion_token = CASE WHEN $2 THEN gen_random_uuid() END
		WHERE id = $1 RETURNING COALESCE(deletion_token::text, '')
	`, e.accountID, pending)
	return token, err
}

func (e eventTx) DeleteAccount() error {
	return deleteAccount(e.ctx, e.tx, e.accountID)
}
