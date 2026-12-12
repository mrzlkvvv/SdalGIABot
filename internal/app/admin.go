package app

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

const (
	Statistics     = "stats"
	RequestCleanup = "cleanup"
	ConfirmCleanup = "cleanup_yes"
	CancelCleanup  = "cleanup_no"
)

func (a Action) IsAdmin() bool {
	switch a.Name {
	case Statistics, RequestCleanup, ConfirmCleanup, CancelCleanup:
		return true
	}
	return false
}

type AnnualStats struct {
	Year, Registered, WithResults, Eligible, Deleted int
}

type AdminTx interface {
	AnnualStats(year int, admins []int64) (AnnualStats, error)
	PrepareCleanup(year int, admins []int64) (token string, count int, err error)
	CancelCleanup(year int, token string) error
	ConfirmCleanup(year int, token string, admins []int64) (int, error)
}

func (c Conversation) adminAction(tx EventTx, event Event) error {
	a := event.Action
	current, err := domain.ResultYear(domain.RegionNovosibirsk, time.Now())
	if err != nil {
		return err
	}
	year := current
	if a.Name != Statistics || a.Value != "" {
		year, err = strconv.Atoi(a.Value)
		if err != nil || year < 1000 || year > current || strconv.Itoa(year) != a.Value {
			return nil
		}
	}
	admins := slices.Collect(maps.Keys(c.AdminIDs))
	heading := ""
	switch a.Name {
	case RequestCleanup:
		token, n, err := tx.PrepareCleanup(year, admins)
		if err != nil {
			return err
		}
		if n > 0 {
			return tx.Reply(Message{
				EditID: event.MessageID,
				Text: fmt.Sprintf("Удалить аккаунты без результатов?\n\nГод регистрации — %d\nК удалению — %d\n\n"+
					"НИМРО не вернул результатов при проверке этих профилей. Результаты могут появиться позже. "+
					"Данные и подписки будут удалены без возможности восстановления.\n\nПодтверждение действует 1 минуту.", year, n),
				Actions: []Action{{Name: ConfirmCleanup, Value: a.Value, MenuID: token}, {Name: CancelCleanup, Value: a.Value, MenuID: token}},
			})
		}
		heading = "Нет аккаунтов для удаления."
	case ConfirmCleanup:
		n, err := tx.ConfirmCleanup(year, a.MenuID, admins)
		if err != nil {
			return err
		}
		if n == 0 {
			heading = "Никто не удалён. Подтверждение недействительно или список аккаунтов изменился. Проверьте статистику и повторите удаление."
		} else {
			heading = fmt.Sprintf("Удалено аккаунтов — %d.", n)
		}
	case CancelCleanup:
		if err := tx.CancelCleanup(year, a.MenuID); err != nil {
			return err
		}
	}
	stats, err := tx.AnnualStats(year, admins)
	if err != nil {
		return err
	}
	msg := Message{
		EditID: event.MessageID,
		Text: fmt.Sprintf("📊 Статистика за %d год\n\nЗарегистрировано — %d\nС результатами — %d\n"+
			"Без результатов — %d\nУдалено за год — %d", year, stats.Registered, stats.WithResults, stats.Registered-stats.WithResults, stats.Deleted),
	}
	if heading != "" {
		msg.Text = heading + "\n\n" + msg.Text
	}
	if year > 1000 {
		msg.Actions = append(msg.Actions, Action{Name: Statistics, Value: strconv.Itoa(year - 1), MenuID: "prev"})
	}
	if year < current {
		msg.Actions = append(msg.Actions, Action{Name: Statistics, Value: strconv.Itoa(year + 1), MenuID: "next"})
	}
	if stats.Eligible > 0 {
		msg.Actions = append(msg.Actions, Action{Name: RequestCleanup, Value: strconv.Itoa(year), MenuID: strconv.Itoa(stats.Eligible)})
	}
	msg.Actions = append(msg.Actions, Action{Name: "home"})
	return tx.Reply(msg)
}
