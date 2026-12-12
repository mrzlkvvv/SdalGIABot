package postgres

import (
	"slices"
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
			send := dialog(t, store)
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
			if !confirmation.MainMenu || !strings.Contains(confirmation.Text, "Проверяю результаты в НИМРО…") {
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
			if err != nil || notice == nil || len(notice.Message.Actions) != 0 || !notice.Message.MainMenu {
				t.Fatalf("notice: %v %v", notice, err)
			}
			if err := store.MarkSent(ctx, *notice); err != nil {
				t.Fatal(err)
			}
			reply := notice.Message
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
			if subjects.Actions[0].Name != app.EditSubjects {
				t.Fatal(subjects)
			}
			edit := send(app.EditSubjects, "", "")
			if !slices.Equal(edit.Subjects, subjects.Subjects) {
				t.Fatal(edit)
			}
			id := edit.Actions[0].MenuID
			send("toggle", "physics", id)
			cancelled := send(app.CancelSubjects, "", id)
			if !slices.Equal(cancelled.Subjects, subjects.Subjects) {
				t.Fatal(cancelled)
			}
			edit = send(app.EditSubjects, "", "")
			current = edit.Actions[0].MenuID
			stale := send(app.SaveSubjects, "", id)
			if !strings.Contains(stale.Text, "закрыто") {
				t.Fatal(stale)
			}
			send("toggle", "physics", current)
			if grade == "9" {
				warning := send(app.SaveSubjects, "", current)
				if !strings.Contains(warning.Text, "хотя бы один") {
					t.Fatal(warning)
				}
			}
			send("toggle", "biology", current)
			var retained string
			const snapshot = `SELECT string_agg(id::text || expires_at::text, ',' ORDER BY subject)
                FROM subscriptions WHERE subject NOT IN ('physics','biology')`
			if err := store.DB.GetContext(ctx, &retained, snapshot); err != nil {
				t.Fatal(err)
			}
			saved := send(app.SaveSubjects, "", current)
			if slices.Contains(saved.Subjects, "physics") || !slices.Contains(saved.Subjects, "biology") {
				t.Fatal(saved)
			}
			if list := send("subjects", "", ""); !slices.Equal(list.Subjects, saved.Subjects) {
				t.Fatal(list)
			}
			var unchanged bool
			if err := store.DB.GetContext(ctx, &unchanged, `SELECT (`+snapshot+`)= $1
                AND EXISTS (SELECT FROM subscriptions WHERE subject='biology')
                AND NOT EXISTS (SELECT FROM subscriptions WHERE subject='physics')
                AND NOT EXISTS (SELECT FROM result_jobs WHERE kind='registration')`, retained); err != nil || !unchanged {
				t.Fatalf("unexpected subscriptions or jobs after edit: %v", err)
			}

		})
	}
}

func dialog(t *testing.T, store *Store) func(string, string, string) app.Message {
	ctx := t.Context()
	seq := 0
	return func(name, value, menu string) app.Message {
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

}

func TestTransfer(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		t.Run(strconv.FormatBool(blocked), func(t *testing.T) {
			store := migratedStore(t)
			ctx := t.Context()
			send := dialog(t, store)
			send("grade", "9", "")
			send("region", "54", "")
			send("text", "Иванов", "")
			send("text", "Иван", "")
			send("skip", "", "")
			menu := send("text", "001234", "").Actions[0].MenuID
			send("toggle", "physics", menu)
			send(app.ConfirmSubjects, "", menu)
			profile := send("profile", "", "")
			if !strings.Contains(profile.Text, "Автоматическое обновление результатов активно") || profile.Actions[0].Name != "transfer" {
				t.Fatal(profile)
			}
			send("transfer", "", "")
			menu = send("text", "1234-5678-9012", "").Actions[0].MenuID
			send("cancel_transfer", "", menu)
			send("transfer", "", "")
			menu = send("text", "1234-5678-9012", "").Actions[0].MenuID
			send("toggle", "math_profile", menu)
			year := time.Now().UTC().Add(7 * time.Hour).Year()
			if !blocked {
				year--
			}
			_, err := store.DB.ExecContext(ctx, `
 WITH saved AS (
 INSERT INTO annual_programs(user_id,year,program) SELECT id,$1,program FROM users RETURNING *
 )
 INSERT INTO results(user_id,year,program,exam_type,subject,provider_subject,score,grade,received_at)
 SELECT user_id,year,program,'oge','math','Математика',20,4,now() FROM saved`, year)
			if err != nil {
				t.Fatal(err)
			}
			reply := send(app.ConfirmSubjects, "", menu)
			var ok bool
			if blocked {
				if !strings.Contains(reply.Text, "следующего года") {
					t.Fatal(reply)
				}
				err = store.DB.GetContext(ctx, &ok, `SELECT program=9 AND passport_number='001234' AND registration_code IS NULL FROM users`)
			} else {
				err = store.DB.GetContext(ctx, &ok, `
 SELECT program=11 AND passport_number IS NULL AND registration_code='1234-5678-9012'
 AND profile_revision=1 AND (SELECT count(*) FROM results)=1
 AND (SELECT array_agg(subject ORDER BY subject) FROM subscriptions)=ARRAY['essay','math_profile','russian']
 AND (SELECT registration_program FROM result_jobs)=11 FROM users`)
			}
			if err != nil || !ok {
				t.Fatalf("transfer: %v %v %v", ok, err, reply)
			}
		})
	}
}

func TestProfileDialog(t *testing.T) {
	for _, grade := range []string{"9", "11"} {
		t.Run(grade, func(t *testing.T) {
			store := migratedStore(t)
			send := dialog(t, store)
			send("grade", grade, "")
			send("region", "54", "")
			send("text", "Иванов", "")
			send("text", "Иван", "")
			key, original, replacement := "registration_code", "1234-5678-9012", "0001-2345-6789"
			if grade == "9" {
				send("text", "Иванович", "")
				key, original, replacement = "passport", "000123", "0001234"
			}
			menu := send("text", original, "").Actions[0].MenuID
			send("toggle", "physics", menu)
			send(app.ConfirmSubjects, "", menu)
			press := func(msg app.Message, name, value string) app.Message {
				t.Helper()
				for _, a := range msg.Actions {
					if a.Name == name && a.Value == value {
						return send(name, value, a.MenuID)
					}
				}
				t.Fatalf("missing %s %s in %v", name, value, msg.Actions)
				return app.Message{}
			}
			profile := send("profile", "", "")
			fields := press(profile, "profile_fields", "")
			card := press(fields, "field", key)
			if strings.Contains(card.Text, original) || !strings.Contains(card.Text, "••") {
				t.Fatal(card)
			}
			cleared := press(card, "clear", key)
			if !strings.Contains(cleared.Text, "приостановлено") {
				t.Fatal(cleared)
			}
			home := send("home", "", "")
			if !strings.Contains(home.Text, app.ProfileFieldName(key)) || !strings.Contains(home.Text, "Изменить данные") {
				t.Fatal(home)
			}
			change := func(field string) app.Message { return press(send("field", field, ""), "change", field) }
			change(key)
			send("start", "", "")
			invalid := send("text", "123", "")
			if !strings.Contains(invalid.Text, "Например") {
				t.Fatal(invalid)
			}
			restored := send("text", replacement, "")
			if !strings.Contains(restored.Text, "активно") || strings.Contains(restored.Text, replacement) {
				t.Fatal(restored)
			}
			if stale := press(card, "clear", key); !strings.Contains(stale.Text, "активно") {
				t.Fatal(stale)
			}
			if grade == "9" {
				if optional := press(send("field", "patronymic", ""), "clear", "patronymic"); !strings.Contains(optional.Text, "активно") {
					t.Fatal(optional)
				}
			}
			change("first_name")
			press(send("text", "123", ""), "field_back", "first_name")
			if profile = send("profile", "", ""); !strings.Contains(profile.Text, "Имя — Иван\n") {
				t.Fatal(profile)
			}
			change("last_name")
			if profile = send("text", "Петров", ""); !strings.Contains(profile.Text, "Фамилия — Петров") {
				t.Fatal(profile)
			}
			other := press(change("region"), "set_region", "other")
			if !strings.Contains(other.Text, "Другой регион") || !strings.Contains(other.Text, "приостановлено") {
				t.Fatal(other)
			}
			edit := send(app.EditSubjects, "", "")
			send("toggle", "biology", edit.Actions[0].MenuID)
			press(edit, app.SaveSubjects, "")
			if job, err := store.ClaimJob(t.Context(), domain.Nimro, time.Minute); err != nil || job != nil {
				t.Fatal(job, err)
			}
			cleared = press(send("field", "region", ""), "clear", "region")
			if !strings.Contains(cleared.Text, "Укажите регион") {
				t.Fatal(cleared)
			}
			restored = press(change("region"), "set_region", "54")
			if !strings.Contains(restored.Text, "активно") {
				t.Fatal(restored)
			}
			if list := send("subjects", "", ""); !slices.Equal(list.Subjects, []string{"physics", "biology"}) {
				t.Fatal(list)
			}
		})
	}
}

func TestEmptyRegistrationThenResultOutsideSelection(t *testing.T) {
	store := migratedStore(t)
	ctx := t.Context()
	send := dialog(t, store)
	send("grade", "11", "")
	send("region", "54", "")
	send("text", "Иванов", "")
	send("text", "Иван", "")
	menu := send("text", "1234-5678-9012", "").Actions[0].MenuID
	send("toggle", "physics", menu)
	send(app.ConfirmSubjects, "", menu)
	claim := func() *app.Job {
		t.Helper()
		job, err := store.ClaimJob(ctx, domain.Nimro, time.Minute)
		if err != nil || job == nil {
			t.Fatal(job, err)
		}
		return job
	}
	receive := func() app.Message {
		t.Helper()
		d, err := store.ClaimDelivery(ctx, "telegram", time.Minute)
		if err != nil || d == nil {
			t.Fatal(d, err)
		}
		if err := store.MarkSent(ctx, *d); err != nil {
			t.Fatal(err)
		}
		return d.Message
	}
	reports := app.Reports{Store: store, ProbeInterval: time.Second}
	job := claim()
	empty := domain.Report{ReceivedAt: time.Now().Add(-time.Minute)}
	for _, first := range []bool{true, false} {
		outcome, err := reports.Record(ctx, *job, empty)
		if err != nil || outcome.Applied != first || outcome.Changed {
			t.Fatal(outcome, err)
		}
	}
	msg := receive()
	if msg.Text != "Результатов пока нет. Я сообщу, когда они появятся." || !msg.MainMenu || len(msg.Actions) != 0 {
		t.Fatal(msg)
	}
	if extra, err := store.ClaimDelivery(ctx, "telegram", time.Minute); extra != nil || err != nil {
		t.Fatal(extra, err)
	}
	if err := store.ScheduleProbes(ctx, domain.Nimro, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	score := uint32(94)
	result := domain.Result{Exam: domain.EGE, Subject: "biology", ProviderSubject: "Биология", Score: &score}
	if _, err := reports.Record(ctx, *claim(), domain.Report{ReceivedAt: time.Now(), Results: []domain.Result{result}}); err != nil {
		t.Fatal(err)
	}
	update := receive()
	if update.Text != "Ваши результаты обновились" || len(update.Actions) != 1 || update.Actions[0].Name != app.OpenResults {
		t.Fatal(update)
	}
	if page := send(app.OpenResults, update.Actions[0].Value, ""); !strings.Contains(page.Text, "Биология — 94 балла") {
		t.Fatal(page)
	}
}
