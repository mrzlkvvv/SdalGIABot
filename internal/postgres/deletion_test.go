package postgres

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/app"
	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

func TestAccountDeletion(t *testing.T) {
	for _, registered := range []bool{false, true} {
		t.Run("registered="+strconv.FormatBool(registered), func(t *testing.T) {
			store := migratedStore(t)
			ctx := t.Context()
			send := dialog(t, store)
			button := func(m app.Message, name string) app.Action {
				t.Helper()
				for _, a := range m.Actions {
					if a.Name == name {
						return a
					}
				}
				t.Fatalf("missing action %s", name)
				return app.Action{}
			}
			for _, input := range [][2]string{{"start", ""}, {"grade", "9"}, {"region", "54"}, {"text", "Иванов"}, {"text", "Иван"}, {"skip", ""}} {
				button(send(input[0], input[1], ""), app.RequestDeletion)
			}
			menu := send("text", "001234", "")
			id := button(menu, "toggle").MenuID
			send("toggle", "physics", id)
			ask := func() string {
				t.Helper()
				msg := send(app.RequestDeletion, "", "")
				token := button(msg, app.ConfirmDeletion).MenuID
				if token == "" || button(msg, app.CancelDeletion).MenuID != token || !strings.Contains(msg.Text, "история результатов") {
					t.Fatal(msg)
				}
				return token
			}
			button(menu, app.RequestDeletion)
			token := ask()
			resumed := send(app.CancelDeletion, "", token)
			if len(resumed.Subjects) != 1 || resumed.Subjects[0] != "physics" || button(resumed, "toggle").MenuID != id {
				t.Fatal(resumed)
			}
			send(app.ConfirmDeletion, "", token)
			var job *app.Job
			if registered {
				send(app.ConfirmSubjects, "", id)
				button(send("profile", "", ""), app.RequestDeletion)
				var err error
				job, err = store.ClaimJob(ctx, domain.Nimro, time.Minute)
				if err != nil || job == nil {
					t.Fatal(job, err)
				}
				if _, err := store.DB.ExecContext(ctx, `
					INSERT INTO annual_programs(user_id,year,program) SELECT id,2025,9 FROM users;
					INSERT INTO results(user_id,year,program,exam_type,subject,provider_subject,score,grade,received_at)
					SELECT id,2025,9,'oge','math','Математика',20,4,now() FROM users;
					INSERT INTO result_notifications(user_id,year,result_keys) SELECT id,2025,'[]' FROM users;
				`); err != nil {
					t.Fatal(err)
				}
			}
			if registered {
				cancel := ask()
				button(send(app.CancelDeletion, "", cancel), "profile_fields")
				abandoned := ask()
				send("home", "", "")
				send(app.ConfirmDeletion, "", abandoned)
			}
			old := ask()
			token = ask()
			if old == token {
				t.Fatal("token was reused")
			}
			send(app.ConfirmDeletion, "", old)
			sender := app.Address{Service: "telegram", ExternalID: 42}
			event := app.Event{ID: "delete", Sender: sender, MessageID: 5, Action: app.Action{Name: app.ConfirmDeletion, MenuID: token}}
			sent := 0
			conversation := app.Conversation{Store: store, Send: func(ctx context.Context, to app.Address, msg app.Message) error {
				sent++
				if to != sender || !msg.RemoveKeyboard || !strings.Contains(msg.Text, "Аккаунт удалён") {
					t.Fatal(to, msg)
				}
				var clean bool
				err := store.DB.GetContext(ctx, &clean, `
					SELECT NOT EXISTS (SELECT FROM users) AND NOT EXISTS (SELECT FROM registrations)
					AND NOT EXISTS (SELECT FROM inbound_events) AND NOT EXISTS (SELECT FROM subscriptions)
					AND NOT EXISTS (SELECT FROM annual_programs) AND NOT EXISTS (SELECT FROM results)
					AND NOT EXISTS (SELECT FROM result_notifications) AND NOT EXISTS (SELECT FROM result_jobs)
					AND NOT EXISTS (SELECT FROM outbox) AND (SELECT sum(deleted) FROM account_deletion_totals)=1`)
				if err != nil || !clean {
					t.Fatal("deletion not committed", err)
				}
				if !registered {
					return errors.New("delivery failed")
				}
				return nil
			}}
			for range 2 {
				if err := conversation.ApplyOnce(ctx, event); err != nil {
					t.Fatal(err)
				}
			}
			if sent != 1 {
				t.Fatalf("sent %d confirmations", sent)
			}
			if job != nil {
				applied, err := store.ForCurrentJob(ctx, *job, time.Now(), func(app.Job, app.ReportTx) error { return errors.New("deleted user accepted") })
				if applied || err != nil {
					t.Fatal(applied, err)
				}
			}
			var count int
			if err := store.DB.GetContext(ctx, &count, "SELECT count(*) FROM users"); err != nil || count != 0 {
				t.Fatal(count, err)
			}
			send("start", "", "")
			send(app.ConfirmDeletion, "", token)
			if err := store.DB.GetContext(ctx, &count, "SELECT count(*) FROM users"); err != nil || count != 1 {
				t.Fatal(count, err)
			}
		})
	}
}
