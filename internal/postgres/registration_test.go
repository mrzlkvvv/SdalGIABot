package postgres

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/app"
	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

func TestRegistrationDialog(t *testing.T) {
	for _, grade := range []string{"9", "11"} {
		t.Run(grade, func(t *testing.T) {
			store := migratedStore(t)
			ctx := t.Context()
			seq := 0
			send := func(name, value, menu string) app.Message {
				t.Helper()
				seq++
				e := app.Event{ID: strconv.Itoa(seq), Sender: app.Address{Service: "telegram", ExternalID: 42}, Action: app.Action{Name: name, Value: value, MenuID: menu}}
				for range 2 {
					if err := (app.Conversation{Store: store}).ApplyOnce(ctx, e); err != nil {
						t.Fatal(err)
					}
				}
				d, err := store.ClaimDelivery(ctx, "telegram", time.Minute)
				if err != nil || d == nil {
					t.Fatalf("delivery %v: %v", d, err)
				}
				if err := store.MarkSent(ctx, *d); err != nil {
					t.Fatal(err)
				}
				return d.Message
			}
			send("start", "", "")
			send("grade", grade, "")
			send("region", "other", "")
			send("region", "54", "")
			send("text", "Иванов", "")
			send("text", "Иван", "")
			var menu app.Message
			if grade == "9" {
				send("skip", "", "")
				send("text", "123", "")
				menu = send("text", "0012345", "")
			} else {
				send("text", "123", "")
				menu = send("text", "1234-5678-9012", "")
			}
			for _, button := range menu.Actions {
				if button.Value == "russian" || button.Value == "math" {
					t.Fatal("automatic subject is selectable", button)
				}
			}
			if len(menu.Actions) == 0 {
				t.Fatal(menu)
			}
			old := menu.Actions[0].MenuID
			send("toggle", "physics", old)
			resumed := send("start", "", "")
			if len(resumed.Subjects) != 1 || resumed.Subjects[0] != "physics" {
				t.Fatal(resumed)
			}
			current := resumed.Actions[0].MenuID
			send(app.ConfirmSubjects, "", old)
			if grade == "11" {
				send("toggle", "math_base", current)
			}
			confirmation := send(app.ConfirmSubjects, "", current)
			if !confirmation.MainMenu || !strings.Contains(confirmation.Text, "в очереди") {
				t.Fatal("registration failed")
			}
			send("start", "", "")
			var ready bool
			err := store.DB.GetContext(ctx, &ready, `SELECT (SELECT count(*) FROM result_jobs)=1 AND EXISTS(
 SELECT FROM nimro_ready_users WHERE passport_number='0012345' OR registration_code='1234-5678-9012')`)
			if err != nil || !ready {
				t.Fatalf("ready=%v err=%v", ready, err)
			}

			var keys string
			if err := store.DB.GetContext(ctx, &keys, `SELECT string_agg(subject, ',' ORDER BY subject) FROM subscriptions`); err != nil {
				t.Fatal(err)
			}
			want := "interview,math,physics,russian"
			if grade == "11" {
				want = "essay,math_base,physics,russian"
			}
			if keys != want {
				t.Fatalf("subscriptions = %s, want %s", keys, want)
			}
			job, err := store.ClaimJob(ctx, domain.Nimro, time.Minute)
			if err != nil || job == nil {
				t.Fatalf("claim: %v %v", job, err)
			}
			mark := int16(4)
			score := uint32(28)
			result := domain.Result{Exam: domain.OGE, Subject: "russian", ProviderSubject: "Русский язык", Grade: &mark, Score: &score}
			if grade == "11" {
				result = domain.Result{Exam: domain.EGE, Subject: "math_base", ProviderSubject: "Базовая математика", Grade: &mark}
			}
			reports := app.Reports{Store: store, ProbeInterval: time.Hour}
			_, err = reports.Record(ctx, *job, domain.Report{ReceivedAt: time.Now(), Results: []domain.Result{result}})
			if err != nil {
				t.Fatal(err)
			}
			notice, err := store.ClaimDelivery(ctx, "telegram", time.Minute)
			if err != nil || notice == nil || len(notice.Message.Actions) != 1 {
				t.Fatalf("notice: %v %v", notice, err)
			}
			if err := store.MarkSent(ctx, *notice); err != nil {
				t.Fatal(err)
			}
			action := notice.Message.Actions[0]
			reply := send(action.Name, action.Value, "")
			expected := "Русский язык — 4 (28 баллов)"
			if grade == "11" {
				expected = "Базовая математика — оценка 4"
			}
			if !strings.Contains(reply.Text, expected) {
				t.Fatal(reply)
			}
			years := send("years", "", "")
			if len(years.Actions) != 2 || years.Actions[0].Name != "year" {
				t.Fatal(years)
			}
			page := send("year", years.Actions[0].Value, "")
			home := send("home", "", "")
			if page.Text != reply.Text || home.Text != reply.Text || !home.MainMenu {
				t.Fatal(page, home)
			}
			subjects := send("subjects", "", "")
			if len(subjects.Subjects) == 0 || subjects.Subjects[0] != "physics" {
				t.Fatal(subjects)
			}
		})
	}
}
