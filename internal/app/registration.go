package app

import (
	"context"

	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

const ConfirmSubjects = "confirm_subjects"

type Registration struct {
	Step, MenuID                  string
	EditingSubjects, Transferring bool
	Program                       domain.Program
	Subjects                      []string
}

// EventTx работает с заблокированным аккаунтом. CompleteRegistration сохраняет
// выбор предметов, подписки и единственное задание первичной проверки.
type EventTx interface {
	Registration() (Registration, error)
	CompleteRegistration(subjects []string, automatic domain.Exam) error
	Reply(Message) error
}

type EventStore interface {
	// Once пропускает обработанное событие отправителя. Идентификатор события и изменения
	// обработчика фиксируются одной транзакцией. Ошибка обработчика отменяет транзакцию.
	Once(ctx context.Context, sender Address, id string, handle func(EventTx) error) error
}

type Conversation struct{ Store EventStore }

var _ Inbox = Conversation{}

func (c Conversation) ApplyOnce(ctx context.Context, event Event) error {
	return c.Store.Once(ctx, event.Sender, event.ID, func(tx EventTx) error {
		switch event.Action.Name {
		case ConfirmSubjects:
			return confirmRegistration(tx, event.Action.MenuID)
		default:
			return tx.Reply(Message{Text: "Это действие недоступно."})
		}
	})
}

func confirmRegistration(tx EventTx, menuID string) error {
	state, err := tx.Registration()
	if err != nil {
		return err
	}
	if state.Step != "subjects" || state.EditingSubjects || state.Transferring || menuID == "" || state.MenuID != menuID {
		return tx.Reply(Message{Text: "Это меню уже закрыто."})
	}
	switch err := domain.ValidateSelection(state.Program, state.Subjects); err {
	case nil:
	case domain.ErrNoSubjects:
		return tx.Reply(Message{Text: "Выберите хотя бы один предмет."})
	case domain.ErrRussianRequired:
		return tx.Reply(Message{Text: "Добавьте русский язык."})
	default:
		return err
	}
	automatic := domain.Interview
	if state.Program == domain.Grade11 {
		automatic = domain.Essay
	}
	if err := tx.CompleteRegistration(state.Subjects, automatic); err != nil {
		return err
	}
	return tx.Reply(Message{Text: "Первая проверка в очереди. Выбранные предметы:", Subjects: state.Subjects})
}
