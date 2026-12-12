package postgres

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/app"
)

func seedStats(t *testing.T) *Store {
	t.Helper()
	store := migratedStore(t)
	_, err := store.DB.ExecContext(t.Context(), `
		INSERT INTO users (service,external_id,registered_at,last_checked_at,program)
		SELECT 'telegram', n, CASE n
		    WHEN 6 THEN NULL
		    WHEN 7 THEN '2025-12-31 16:59:59+00'::timestamptz
		    ELSE '2025-12-31 17:00+00'::timestamptz END,
		    CASE WHEN n <> 4 THEN now() END, 9
		FROM generate_series(1,7) n;
		INSERT INTO registrations (user_id,step)
		SELECT id, CASE external_id WHEN 3 THEN 'edit_region' WHEN 6 THEN 'class' ELSE 'complete' END FROM users;
		INSERT INTO annual_programs(user_id,year,program) SELECT id,2027,9 FROM users WHERE external_id=3;
		INSERT INTO results(user_id,year,program,exam_type,subject,provider_subject,score,grade,received_at)
		SELECT user_id,year,9,'oge',subject,subject,20,4,now() FROM annual_programs CROSS JOIN unnest(ARRAY['math','physics']) subject;
		INSERT INTO account_deletion_totals(year,deleted) VALUES(2026,8);
	`)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestAnnualStats(t *testing.T) {
	store := seedStats(t)
	for _, want := range []app.AnnualStats{
		{Year: 2026, Registered: 5, WithResults: 1, Eligible: 2, Deleted: 8},
		{Year: 2025, Registered: 1, Eligible: 1},
		{Year: 2027},
	} {
		err := store.Once(t.Context(), app.Address{Service: "telegram", ExternalID: 5}, strconv.Itoa(want.Year), func(tx app.EventTx) error {
			got, err := tx.AnnualStats(want.Year, []int64{5})
			if err == nil && got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestAdminCleanup(t *testing.T) {
	store := seedStats(t)
	ctx := t.Context()
	admins := map[int64]struct{}{5: {}, 7: {}}
	c := app.Conversation{Store: store, AdminIDs: admins}
	seq := 0
	send := func(id int64, action app.Action) *app.Message {
		t.Helper()
		seq++
		e := app.Event{ID: strconv.Itoa(seq), Sender: app.Address{Service: "telegram", ExternalID: id}, Action: action, MessageID: 42}
		for range 2 {
			if err := c.ApplyOnce(ctx, e); err != nil {
				t.Fatal(err)
			}
		}
		d, err := store.ClaimDelivery(ctx, "telegram", time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if d == nil {
			return nil
		}
		if d.Recipient != e.Sender || d.Message.EditID != 42 {
			t.Fatal(d)
		}
		if err := store.MarkSent(ctx, *d); err != nil {
			t.Fatal(err)
		}
		return &d.Message
	}
	button := func(m *app.Message, name string) app.Action {
		t.Helper()
		if m == nil {
			t.Fatal("missing reply")
		}
		for _, a := range m.Actions {
			if a.Name == name {
				return a
			}
		}
		t.Fatalf("no %q in %+v", name, m)
		return app.Action{}
	}
	stats := app.Action{Name: app.Statistics, Value: "2026"}
	if reply := send(2, stats); reply != nil {
		t.Fatal(reply)
	}
	page := send(5, stats)
	for _, line := range []string{"Зарегистрировано — 5", "С результатами — 1", "Без результатов — 4", "Удалено за год — 8"} {
		if !strings.Contains(page.Text, line) {
			t.Fatal(page)
		}
	}
	previous := button(page, app.Statistics)
	if previous.Value != "2025" || !strings.Contains(send(5, previous).Text, "Зарегистрировано — 1") {
		t.Fatal(previous)
	}
	request := button(page, app.RequestCleanup)
	if request.MenuID != "2" {
		t.Fatal(request)
	}
	ask := func() app.Action {
		t.Helper()
		m := send(5, request)
		a := button(m, app.ConfirmCleanup)
		if a.MenuID == "" || a.MenuID != button(m, app.CancelCleanup).MenuID || !strings.Contains(m.Text, "1 минуту") {
			t.Fatal(m)
		}
		return a
	}
	rejected := func(id int64, a app.Action) {
		t.Helper()
		m := send(id, a)
		if m == nil || !strings.Contains(m.Text, "Никто не удалён") {
			t.Fatal(m)
		}
	}
	exec := func(query string) {
		t.Helper()
		if _, err := store.DB.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	old := ask()
	var validTTL bool
	if err := store.DB.GetContext(ctx, &validTTL, `
 SELECT expires_at > clock_timestamp() + INTERVAL '50 seconds'
 AND expires_at <= clock_timestamp() + INTERVAL '1 minute' FROM admin_cleanup
	`); err != nil || !validTTL {
		t.Fatal(validTTL, err)
	}
	a := ask()
	rejected(5, old)
	if reply := send(2, a); reply != nil {
		t.Fatal(reply)
	}
	rejected(7, a)
	wrong := a
	wrong.Value = "2025"
	rejected(5, wrong)
	cancel := a
	cancel.Name = app.CancelCleanup
	send(5, cancel)
	rejected(5, a)
	a = ask()
	exec("UPDATE admin_cleanup SET expires_at=now()")
	rejected(5, a)
	a = ask()
	exec("UPDATE users SET last_checked_at=CASE WHEN external_id=4 THEN now() END WHERE external_id IN (1,4)")
	rejected(5, a)
	a = ask()
	exec(`
		INSERT INTO annual_programs(user_id,year,program) SELECT id,2026,9 FROM users WHERE external_id=2;
		INSERT INTO results(user_id,year,program,exam_type,subject,provider_subject,score,grade,received_at)
		SELECT id,2026,9,'oge','math','Математика',20,4,now() FROM users WHERE external_id=2;
	`)
	rejected(5, a)
	a = ask()
	exec("UPDATE users SET profile_revision=profile_revision+1 WHERE external_id=4")
	rejected(5, a)
	a = ask()
	m := send(5, a)
	if !strings.Contains(m.Text, "Удалено аккаунтов — 1.") || !strings.Contains(m.Text, "Зарегистрировано — 4") {
		t.Fatal(m)
	}
	rejected(5, a)
	var ok bool
	if err := store.DB.GetContext(ctx, &ok, `
		SELECT (SELECT array_agg(external_id ORDER BY external_id) FROM users)=ARRAY[1,2,3,5,6,7]::bigint[]
		AND (SELECT count(*) FROM registrations)=6 AND NOT EXISTS (SELECT FROM admin_cleanup)
		AND (SELECT sum(deleted) FROM account_deletion_totals)=9
	`); err != nil || !ok {
		t.Fatal(ok, err)
	}
}

func TestBulkDeletionCount(t *testing.T) {
	store := seedStats(t)
	err := store.Once(t.Context(), app.Address{Service: "telegram", ExternalID: 5}, "bulk", func(tx app.EventTx) error {
		ids := []int64{5}
		token, n, err := tx.PrepareCleanup(2026, ids)
		if err != nil || n != 2 {
			t.Fatal(n, err)
		}
		n, err = tx.ConfirmCleanup(2026, token, ids)
		if err != nil || n != 2 {
			t.Fatal(n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err := store.DB.GetContext(t.Context(), &ok, `
		SELECT (SELECT count(*) FROM users)=5 AND (SELECT sum(deleted) FROM account_deletion_totals)=10
	`); err != nil || !ok {
		t.Fatal(ok, err)
	}
}

func TestCleanupRechecksAfterConcurrentReport(t *testing.T) {
	store := seedStats(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	sender := app.Address{Service: "telegram", ExternalID: 5}
	admins := []int64{5}
	var token string
	if err := store.Once(ctx, sender, "prepare", func(tx app.EventTx) error {
		var err error
		token, _, err = tx.PrepareCleanup(2026, admins)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	report, err := store.DB.BeginTxx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = report.Rollback() }()
	var updaterPID int
	if err := report.GetContext(ctx, &updaterPID, "SELECT pg_backend_pid() FROM users WHERE external_id=1 FOR NO KEY UPDATE"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- store.Once(ctx, sender, "confirm", func(tx app.EventTx) error {
			count, err := tx.ConfirmCleanup(2026, token, admins)
			if count != 0 {
				return fmt.Errorf("deleted %d users after concurrent report", count)
			}
			return err
		})
	}()
	for {
		var blocked bool
		if err := report.GetContext(ctx, &blocked, `
		SELECT EXISTS(SELECT FROM pg_locks WHERE NOT granted AND $1 = ANY(pg_blocking_pids(pid)))
	`, updaterPID); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("confirmation did not wait for report: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	if _, err := report.ExecContext(ctx, `
		INSERT INTO annual_programs(user_id,year,program) SELECT id,2026,9 FROM users WHERE external_id=1;
		INSERT INTO results(user_id,year,program,exam_type,subject,provider_subject,score,grade,received_at)
		SELECT id,2026,9,'oge','math','Математика',20,4,now() FROM users WHERE external_id=1;
	`); err != nil {
		t.Fatal(err)
	}
	if err := report.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
