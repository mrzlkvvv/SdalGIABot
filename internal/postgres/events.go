package postgres

import (
	"context"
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
	if sender.Service == "" || id == "" {
		return errors.New("inbound event requires a service and event ID")
	}
	return s.InTransaction(ctx, func(tx *sqlx.Tx) error {
		var accountID string
		err := tx.GetContext(ctx, &accountID, `
			INSERT INTO users (service, external_id) VALUES ($1, $2)
			ON CONFLICT (service, external_id) DO UPDATE SET external_id = EXCLUDED.external_id
			RETURNING id
		`, sender.Service, sender.ExternalID)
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
		       transfer_code IS NOT NULL, COALESCE(r.program, u.program, 0), to_json(CASE WHEN step = 'complete' THEN COALESCE(confirmed_subjects, '{}') ELSE subject_draft END),
		       COALESCE(region_code, 0), COALESCE(last_name, ''), COALESCE(first_name, ''),
		       COALESCE(patronymic, ''), COALESCE(passport_number, ''), COALESCE(registration_code, ''),
		       last_checked_at IS NOT NULL
		FROM registrations r JOIN users u ON u.id = r.user_id
		WHERE user_id = $1
	`, e.accountID).Scan(&state.Step, &state.MenuID, &state.EditingSubjects, &state.Transferring,
		&state.Program, &draft, &state.Profile.Region, &state.Profile.LastName, &state.Profile.FirstName,
		&state.Profile.Patronymic, &state.Profile.PassportNumber, &state.Profile.RegistrationCode, &state.Checked)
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
	var registeredAt time.Time
	err := e.tx.QueryRowxContext(e.ctx, `
		UPDATE users u
		SET registered_at = CURRENT_TIMESTAMP, program = r.program
		FROM registrations r
		WHERE r.user_id = u.id AND u.id = $1 AND u.registered_at IS NULL
			AND r.step = 'subjects' AND NOT r.editing_subjects AND r.transfer_code IS NULL
		RETURNING u.program, COALESCE(u.region_code, 0), u.registered_at
	`, e.accountID).Scan(&program, &region, &registeredAt)
	if err != nil {
		return fmt.Errorf("complete registration: %w", err)
	}
	provider, ok := domain.ProviderFor(region, program)
	if !ok {
		return fmt.Errorf("no provider for region %d and program %d", region, program)
	}
	if _, err := e.tx.ExecContext(e.ctx, `
		UPDATE registrations
		SET step = 'complete', program = NULL, subject_menu = NULL,
		    subject_draft = '{}', confirmed_subjects = $2
		WHERE user_id = $1
	`, e.accountID, subjects); err != nil {
		return err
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
		automatic, automatic.AutomaticSubject(), domain.SubscriptionExpiry(registeredAt)); err != nil {
		return fmt.Errorf("create registration subscriptions: %w", err)
	}
	_, err = e.tx.ExecContext(e.ctx, `
		INSERT INTO result_jobs (user_id, provider, kind, registration_program)
		VALUES ($1, $2, 'registration', $3)
	`, e.accountID, provider, program)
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
		UPDATE registrations SET step = $2, program = $3, subject_draft = $4,
		    subject_menu = CASE WHEN $2 = 'subjects' THEN COALESCE(NULLIF($5, '')::uuid, gen_random_uuid()) END
		WHERE user_id = $1 RETURNING COALESCE(subject_menu::text, '')
	`, e.accountID, s.Step, s.Program, s.Subjects, s.MenuID)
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
