package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/app"
)

func migratedStore(t *testing.T) *Store {
	t.Helper()
	store := testStore(t)
	if err := store.Migrate(t.Context(), os.DirFS("../../"+MigrationsDir)); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestRegistrationConfirmationCommitsOnce(t *testing.T) {
	store := migratedStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	sender := app.Address{Service: "telegram", ExternalID: 1}
	if err := store.Once(ctx, sender, "begin", func(app.EventTx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	const menuID = "00000000-0000-0000-0000-000000000001"
	_, err := store.DB.ExecContext(ctx, `
		UPDATE users SET region_code = 54, first_name = 'Иван', last_name = 'Иванов', passport_number = '000001';
		UPDATE registrations SET step = 'subjects', program = 9, subject_draft = '{russian}', subject_menu = '`+menuID+`';
	`)
	if err != nil {
		t.Fatal(err)
	}
	conversation := app.Conversation{Store: store}
	event := app.Event{ID: "confirm", Sender: sender, Action: app.Action{Name: app.ConfirmSubjects, MenuID: menuID}}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- conversation.ApplyOnce(ctx, event) }()
	}
	if err := errors.Join(<-results, <-results); err != nil {
		t.Fatal(err)
	}
	var ready bool
	err = store.DB.GetContext(ctx, &ready, `
		SELECT (SELECT count(*) FROM nimro_ready_users) = 1
			AND (SELECT count(*) FROM outbox) = 1
			AND (SELECT count(*) FROM result_jobs WHERE kind = 'registration' AND registration_program = 9) = 1
			AND (SELECT array_agg(subject ORDER BY subject) FROM nimro_ready_subscriptions) = ARRAY['interview', 'math', 'russian']
			AND (SELECT confirmed_subjects FROM registrations WHERE step = 'complete') = ARRAY['russian', 'math']
	`)
	if err != nil || !ready {
		t.Fatalf("completed registration consistent: %v, error: %v", ready, err)
	}
}

func TestOutboxRollbackOrderAndClaimRecovery(t *testing.T) {
	store := migratedStore(t)
	ctx := t.Context()
	sender := app.Address{Service: "telegram", ExternalID: 123}
	message := app.Message{Text: "Первое", Actions: []app.Action{{Name: "action", MenuID: "menu"}}, Subjects: []string{"russian"}}
	failed := errors.New("handler failed")
	if err := store.Once(ctx, sender, "1", func(tx app.EventTx) error {
		if err := tx.Reply(message); err != nil {
			return err
		}
		return failed
	}); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if err := store.Once(ctx, sender, "1", func(tx app.EventTx) error {
		if err := tx.Reply(message); err != nil {
			return err
		}
		return tx.Reply(app.Message{Text: "Второе"})
	}); err != nil {
		t.Fatal(err)
	}

	claim := func(service string) *app.Delivery {
		t.Helper()
		delivery, err := store.ClaimDelivery(ctx, service, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return delivery
	}
	if other := claim("vk"); other != nil {
		t.Fatalf("claimed another service's message: %+v", other)
	}
	first := claim(sender.Service)
	if first == nil || first.Recipient != sender || first.Message.Text != message.Text ||
		len(first.Message.Actions) != 1 || first.Message.Actions[0] != message.Actions[0] ||
		len(first.Message.Subjects) != 1 || first.Message.Subjects[0] != message.Subjects[0] {
		t.Fatalf("unexpected first delivery: %+v", first)
	}
	if next := claim(sender.Service); next != nil {
		t.Fatalf("message overtook active lease: %+v", next)
	}
	if err := store.RetryDelivery(ctx, *first, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if next := claim(sender.Service); next != nil {
		t.Fatalf("message overtook scheduled retry: %+v", next)
	}
	_, err := store.DB.ExecContext(ctx, `
		UPDATE outbox
		SET available_at = now(), claim_id = $2, claimed_until = now() - INTERVAL '1 second'
		WHERE id = $1
	`, first.ID, first.ClaimID)
	if err != nil {
		t.Fatal(err)
	}
	recovered := claim(sender.Service)
	if recovered == nil || recovered.ID != first.ID || recovered.ClaimID == first.ClaimID {
		t.Fatalf("expected a fresh claim for first message, got %+v", recovered)
	}
	if err := store.MarkSent(ctx, *first); err != nil {
		t.Fatal(err)
	}
	if next := claim(sender.Service); next != nil {
		t.Fatalf("stale claim released the next message: %+v", next)
	}
	if err := store.MarkSent(ctx, *recovered); err != nil {
		t.Fatal(err)
	}
	second := claim(sender.Service)
	if second == nil || second.Message.Text != "Второе" {
		t.Fatalf("unexpected second delivery: %+v", second)
	}
	if err := store.DeleteBlockedAccount(ctx, second.AccountID); err != nil {
		t.Fatal(err)
	}
	if err := store.Once(ctx, sender, "new", func(tx app.EventTx) error { return tx.Reply(message) }); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteBlockedAccount(ctx, second.AccountID); err != nil {
		t.Fatal(err)
	}
	if next := claim(sender.Service); next == nil || next.AccountID == second.AccountID {
		t.Fatalf("old deletion affected the new account: %+v", next)
	}
	var deleted int
	if err := store.DB.GetContext(ctx, &deleted, "SELECT deleted FROM account_deletion_totals"); err != nil {
		t.Fatal(err)
	}
	if deleted != 1 {
		t.Fatalf("deletion count = %d, want 1", deleted)
	}
}
