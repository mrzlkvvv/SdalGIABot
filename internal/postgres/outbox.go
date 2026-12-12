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
)

var _ app.Outbox = (*Store)(nil)

type messageKeyboard struct {
	MainMenu bool         `json:"main_menu,omitempty"`
	EditID   int          `json:"edit_id,omitempty"`
	Actions  []app.Action `json:"actions,omitempty"`
	Subjects []string     `json:"subjects,omitempty"`
}

func enqueueMessage(ctx context.Context, tx *sqlx.Tx, accountID string, message app.Message) error {
	keyboard, err := json.Marshal(messageKeyboard{MainMenu: message.MainMenu, EditID: message.EditID, Actions: message.Actions, Subjects: message.Subjects})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO outbox (user_id, body, keyboard) VALUES ($1, $2, $3::jsonb)
	`, accountID, message.Text, keyboard)
	return err
}

func (s *Store) ClaimDelivery(ctx context.Context, service string, lease time.Duration) (*app.Delivery, error) {
	if lease < time.Microsecond {
		return nil, errors.New("delivery lease must be at least one microsecond")
	}
	var delivery app.Delivery
	var keyboardJSON []byte
	err := s.InTransaction(ctx, func(tx *sqlx.Tx) error {
		err := tx.QueryRowxContext(ctx, `
			WITH ready AS (
				SELECT m.id, u.external_id
				FROM outbox m JOIN users u ON u.id = m.user_id
				WHERE u.service = $1 AND m.sent_at IS NULL AND NOT m.superseded
					AND m.available_at <= CURRENT_TIMESTAMP
					AND (m.claimed_until IS NULL OR m.claimed_until <= CURRENT_TIMESTAMP)
					AND NOT EXISTS (
						SELECT FROM outbox preceding
						WHERE preceding.user_id = m.user_id AND preceding.sequence_no < m.sequence_no
							AND preceding.sent_at IS NULL AND NOT preceding.superseded
					)
				ORDER BY m.available_at, m.sequence_no
				LIMIT 1
				FOR UPDATE OF m SKIP LOCKED
			)
			UPDATE outbox m
			SET claim_id = gen_random_uuid(), claimed_until = clock_timestamp() + make_interval(secs => $2)
			FROM ready WHERE m.id = ready.id
			RETURNING m.id, m.claim_id, m.user_id, ready.external_id, m.body, COALESCE(m.keyboard, '{}'::jsonb)
		`, service, lease.Seconds()).Scan(&delivery.ID, &delivery.ClaimID, &delivery.AccountID,
			&delivery.Recipient.ExternalID, &delivery.Message.Text, &keyboardJSON)
		if err != nil {
			return err
		}
		var keyboard messageKeyboard
		if err := json.Unmarshal(keyboardJSON, &keyboard); err != nil {
			return fmt.Errorf("decode outbox message %s: %w", delivery.ID, err)
		}
		delivery.Message.MainMenu = keyboard.MainMenu
		delivery.Message.EditID = keyboard.EditID
		delivery.Message.Actions = keyboard.Actions
		delivery.Message.Subjects = keyboard.Subjects
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	delivery.Recipient.Service = service
	return &delivery, nil
}

func (s *Store) MarkSent(ctx context.Context, delivery app.Delivery) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE outbox SET sent_at = clock_timestamp(), claim_id = NULL, claimed_until = NULL
		WHERE id = $1 AND claim_id = $2
	`, delivery.ID, delivery.ClaimID)
	return err
}

func (s *Store) RetryDelivery(ctx context.Context, delivery app.Delivery, next time.Time) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE outbox SET available_at = $3, claim_id = NULL, claimed_until = NULL
		WHERE id = $1 AND claim_id = $2
	`, delivery.ID, delivery.ClaimID, next)
	return err
}

func (s *Store) DeleteBlockedAccount(ctx context.Context, accountID string) error {
	return deleteAccount(ctx, s.DB, accountID)
}

func deleteAccount(ctx context.Context, db sqlx.ExecerContext, accountID string) error {
	_, err := db.ExecContext(ctx, `
		WITH removed AS (
			DELETE FROM users WHERE id = $1 RETURNING id
		)
		INSERT INTO account_deletion_totals (year, deleted)
		SELECT EXTRACT(YEAR FROM clock_timestamp() AT TIME ZONE 'Asia/Novosibirsk')::integer, 1
		FROM removed
		ON CONFLICT (year) DO UPDATE SET deleted = account_deletion_totals.deleted + EXCLUDED.deleted
	`, accountID)
	return err
}
