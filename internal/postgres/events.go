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
		       transfer_code IS NOT NULL, COALESCE(program, 0), to_json(subject_draft)
		FROM registrations
		WHERE user_id = $1
	`, e.accountID).Scan(&state.Step, &state.MenuID, &state.EditingSubjects, &state.Transferring, &state.Program, &draft)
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
