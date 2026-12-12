package app

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

const (
	ConfirmSubjects = "confirm_subjects"
	EditSubjects    = "edit_subjects"
	SaveSubjects    = "save_subjects"
	CancelSubjects  = "cancel_subjects"
)

type Registration struct {
	Profile                                domain.Profile
	Checked                                bool
	Step, MenuID                           string
	EditingSubjects, Active, HasCurrentOGE bool
	TransferCode, DeletionToken            string
	Program                                domain.Program
	Subjects                               []string
}

// EventTx работает с заблокированным аккаунтом. CompleteRegistration сохраняет
// выбор предметов, подписки и единственное задание первичной проверки.
type EventTx interface {
	AdminTx
	Registration() (Registration, error)
	SaveRegistration(Registration) (Registration, error)
	ResultYears() ([]int, error)
	Results(notification string, year int) ([]ResultRow, error)
	CompleteRegistration(subjects []string, automatic domain.Exam) error
	SetDeletionPending(bool) (string, error)
	DeleteAccount() error
	UpdateProfile(domain.Profile) error
	UpdateSubjects(domain.Program, int16, []string) error
	Reply(Message) error
}

type EventStore interface {
	// Once пропускает обработанное событие отправителя. Идентификатор события и изменения
	// обработчика фиксируются одной транзакцией. Ошибка обработчика отменяет транзакцию.
	Once(ctx context.Context, sender Address, id string, handle func(EventTx) error) error
	// OnceExisting пропускает нажатия кнопок после удаления аккаунта.
	OnceExisting(ctx context.Context, sender Address, id string, handle func(EventTx) error) error
}

type Conversation struct {
	AdminIDs map[int64]struct{}
	Store    EventStore
	Send     func(context.Context, Address, Message) error
}

var _ Inbox = Conversation{}

func (c Conversation) ApplyOnce(ctx context.Context, event Event) error {
	if event.Action.IsAdmin() {
		if _, ok := c.AdminIDs[event.Sender.ExternalID]; !ok || event.Sender.Service != "telegram" {
			return nil
		}
	}
	switch event.Action.Name {
	case RequestDeletion, ConfirmDeletion, CancelDeletion:
		return c.handleDeletion(ctx, event)
	}
	once := c.Store.Once
	if event.MessageID != 0 {
		once = c.Store.OnceExisting
	}
	return once(ctx, event.Sender, event.ID, func(tx EventTx) error {
		state, err := tx.Registration()
		if err != nil {
			return err
		}
		if state.DeletionToken != "" {
			if _, err := tx.SetDeletionPending(false); err != nil {
				return err
			}
		}
		if event.Action.IsAdmin() {
			return c.adminAction(tx, event)
		}
		action := event.Action
		if action.Name == OpenResults && action.Value != "" {
			return showResults(tx, state, event)
		}
		if strings.HasPrefix(state.Step, "edit_") {
			return editProfile(tx, state, event)
		}
		if action.Name == ConfirmSubjects || action.Name == SaveSubjects {
			if state.EditingSubjects != (action.Name == SaveSubjects) {
				return tx.Reply(Message{Text: "Это меню уже закрыто."})
			}
			return confirmSelection(tx, state, action.MenuID)
		}
		if action.Name == CancelSubjects {
			if !state.EditingSubjects || action.MenuID == "" || action.MenuID != state.MenuID {
				return tx.Reply(Message{Text: "Это меню уже закрыто."})
			}
			action = Action{Name: "subjects"}
			event.Action = action
		}
		if action.Name == "transfer" && state.Step == "complete" && state.Program == domain.Grade9 {
			if state.Profile.Region != domain.RegionNovosibirsk || state.Profile.FirstName == "" || state.Profile.LastName == "" {
				return tx.Reply(profileMessage(state))
			}
			if state.HasCurrentOGE {
				return tx.Reply(Message{Text: transferBlocked, Actions: []Action{{Name: "home"}}})
			}
			state.Step = "transfer_code"
			state.Program = 0
			state.Subjects = []string{}
			if _, err := tx.SaveRegistration(state); err != nil {
				return err
			}
			return tx.Reply(prompt(state))
		}
		if state.Step == "transfer_code" || state.TransferCode != "" || state.EditingSubjects {
			switch action.Name {
			case "cancel_transfer", "profile", "home", "subjects", "years":
				if action.Name == "cancel_transfer" && (state.EditingSubjects || action.MenuID != state.MenuID) {
					return tx.Reply(Message{Text: "Это меню уже закрыто."})
				}
				state, err = discardDraft(tx)
				if err != nil {
					return err
				}
				if action.Name == "cancel_transfer" {
					event.Action = Action{Name: "profile"}
				}
				return navigate(tx, state, event)
			}
		}
		if state.Step == "complete" {
			if action.Name != EditSubjects {
				return navigate(tx, state, event)
			}
			state.Step = "subjects"
			state.EditingSubjects = true
			state.Subjects = state.Program.Electives(state.Subjects)
		}
		if state.Step == "subjects" && action.Name != "toggle" {
			state.MenuID = ""
			state, err = tx.SaveRegistration(state)
			if err != nil {
				return err
			}
			return tx.Reply(prompt(state))
		}
		if action.Name == "toggle" && (state.Step != "subjects" || action.MenuID != state.MenuID) {
			return tx.Reply(Message{Text: "Это меню уже закрыто."})
		}
		if action.Name == "start" || action.Name == "home" {
			return tx.Reply(prompt(state))
		}
		warning := advance(&state, action)
		if warning == "" {
			state, err = tx.SaveRegistration(state)
			if err != nil {
				return err
			}
		}
		reply := prompt(state)
		if warning != "" {
			reply.Text = warning + "\n\n" + reply.Text
		}
		if action.Name == "toggle" && action.MenuID == state.MenuID && state.Step == "subjects" {
			reply.EditID = event.MessageID
		}
		return tx.Reply(reply)
	})
}

var (
	validName = regexp.MustCompile(`^\p{L}+(?:[- '’]\p{L}+)*$`)
	passport  = regexp.MustCompile("^[0-9]{6,}$")
	code      = regexp.MustCompile("^[0-9]{4}-[0-9]{4}-[0-9]{4}$")
)

func advance(s *Registration, a Action) string {
	value := strings.TrimSpace(a.Value)
	const stale = "Выберите один из вариантов ниже."
	switch s.Step {
	case "class":
		if a.Name != "grade" || (value != "9" && value != "11") {
			return stale
		}
		s.Program = domain.Grade9
		if value == "11" {
			s.Program = domain.Grade11
		}
		s.Step = "region"
	case "region":
		if a.Name != "region" {
			return stale
		}
		if value != "54" {
			return "Сейчас доступны только результаты Новосибирской области."
		}
		s.Profile.Region = domain.RegionNovosibirsk
		s.Step = "last_name"
	case "last_name", "first_name", "patronymic":
		if s.Step == "patronymic" && a.Name == "skip" {
			s.Step = "passport"
			return ""
		}
		if a.Name != "text" || !validName.MatchString(value) {
			examples := map[string]string{"last_name": "Иванов", "first_name": "Иван", "patronymic": "Иванович"}
			return "Используйте буквы. Например, " + examples[s.Step] + "."
		}
		switch s.Step {
		case "last_name":
			s.Profile.LastName = value
			s.Step = "first_name"
		case "first_name":
			s.Profile.FirstName = value
			s.Step = "patronymic"
			if s.Program == domain.Grade11 {
				s.Step = "registration_code"
			}
		case "patronymic":
			s.Profile.Patronymic = value
			s.Step = "passport"
		}
	case "passport":
		if a.Name != "text" || !passport.MatchString(value) {
			return "Нужно хотя бы 6 цифр без пробелов. Например, 001234."
		}
		s.Profile.PassportNumber = value
		s.Step = "subjects"
	case "registration_code", "transfer_code":
		if a.Name != "text" || !code.MatchString(value) {
			return "Проверьте цифры и дефисы."
		}
		if s.Step == "transfer_code" {
			s.TransferCode = value
			s.Program = domain.Grade11
		} else {
			s.Profile.RegistrationCode = value
		}
		s.Step = "subjects"
	case "subjects":
		if a.Name != "toggle" || a.MenuID == "" || a.MenuID != s.MenuID {
			return stale
		}
		if slices.Contains(s.Program.RequiredSubjects(), value) || !slices.ContainsFunc(domain.Subjects(s.Program), func(subject domain.Subject) bool { return subject.Key == value }) {
			return stale
		}
		if i := slices.Index(s.Subjects, value); i >= 0 {
			s.Subjects = slices.Delete(s.Subjects, i, i+1)
		} else {
			s.Subjects = append(s.Subjects, value)
		}
	default:
		return stale
	}
	return ""
}

func prompt(s Registration) Message {
	msg := stepPrompt(s)
	if !s.EditingSubjects && s.TransferCode == "" && s.Step != "transfer_code" {
		msg.Actions = append(msg.Actions, Action{Name: RequestDeletion})
	}
	return msg
}

func stepPrompt(s Registration) Message {
	switch s.Step {
	case "class":
		return Message{Text: "Я сообщаю результаты ОГЭ и ЕГЭ для Новосибирской области по данным НИМРО.\n\nВ каком вы классе?", Actions: []Action{{Name: "grade", Value: "9"}, {Name: "grade", Value: "11"}}}
	case "region":
		return Message{Text: "В каком регионе вы сдаёте экзамены?", Actions: []Action{{Name: "region", Value: "54"}, {Name: "region", Value: "other"}}}
	case "last_name":
		return Message{Text: "Введите фамилию, как в документе."}
	case "first_name":
		return Message{Text: "Введите имя."}
	case "patronymic":
		return Message{Text: "Введите отчество или пропустите этот шаг, если его нет.", Actions: []Action{{Name: "skip"}}}
	case "passport":
		return Message{Text: "Введите номер паспорта без серии."}
	case "transfer_code":
		return Message{Text: "Введите код регистрации из уведомления о ЕГЭ.\nНапример, 1234-5678-9012.\n\nПосле подтверждения подписки ОГЭ заменятся подписками ЕГЭ. Результаты прошлых лет сохранятся.", Actions: []Action{{Name: "cancel_transfer"}}}
	case "registration_code":
		return Message{Text: "Введите код регистрации из уведомления о ЕГЭ.\nНапример, 1234-5678-9012."}
	default:
		text := "Выберите предметы ОГЭ. Нажмите ещё раз, чтобы снять отметку."
		if s.Program == domain.Grade11 {
			text = "Выберите предметы ЕГЭ. Отметьте нужный уровень математики."
		}
		msg := Message{Text: text + "\n" + automaticNote(s.Program), Subjects: s.Program.Electives(s.Subjects)}
		for _, subject := range domain.Subjects(s.Program) {
			if slices.Contains(s.Program.RequiredSubjects(), subject.Key) {
				continue
			}
			msg.Actions = append(msg.Actions, Action{Name: "toggle", Value: subject.Key, MenuID: s.MenuID})
		}
		if s.EditingSubjects {
			msg.Actions = append(msg.Actions, Action{Name: SaveSubjects, MenuID: s.MenuID}, Action{Name: CancelSubjects, MenuID: s.MenuID})
			return msg
		}
		msg.Actions = append(msg.Actions, Action{Name: ConfirmSubjects, MenuID: s.MenuID})
		if s.TransferCode != "" {
			msg.Actions = append(msg.Actions, Action{Name: "cancel_transfer", MenuID: s.MenuID})
		}
		return msg
	}
}

func automaticNote(program domain.Program) string {
	if program == domain.Grade11 {
		return "Автоматически добавлены русский язык и итоговое сочинение."
	}
	return "Автоматически добавлены русский язык, математика и итоговое собеседование."
}

func confirmSelection(tx EventTx, state Registration, menuID string) error {
	if state.Step != "subjects" || menuID == "" || state.MenuID != menuID {
		return tx.Reply(Message{Text: "Это меню уже закрыто."})
	}
	if state.TransferCode != "" && state.HasCurrentOGE {
		if _, err := discardDraft(tx); err != nil {
			return err
		}
		return tx.Reply(Message{Text: transferBlocked, Actions: []Action{{Name: "home"}}})
	}
	switch err := domain.ValidateSelection(state.Program, state.Subjects); err {
	case nil:
	case domain.ErrNoSubjects:
		return tx.Reply(Message{Text: "Выберите хотя бы один предмет."})
	default:
		return err
	}
	automatic := domain.Interview
	if state.Program == domain.Grade11 {
		automatic = domain.Essay
	}
	electives := state.Program.Electives(state.Subjects)
	subjects := append(state.Program.RequiredSubjects(), electives...)
	if state.EditingSubjects {
		// При паузе предметы остаются подписками НИМРО до восстановления региона.
		region := state.Profile.Region
		if region == 0 || region == domain.RegionOther {
			region = domain.RegionNovosibirsk
		}
		if err := tx.UpdateSubjects(state.Program, region, subjects); err != nil {
			return err
		}
		state.Subjects = subjects
		return tx.Reply(subjectList(state))
	}
	if err := tx.CompleteRegistration(subjects, automatic); err != nil {
		return err
	}
	return tx.Reply(Message{MainMenu: true, Text: checkingResults + "\n" + automaticNote(state.Program), Subjects: electives})
}

const transferBlocked = "За этот год уже есть результаты ОГЭ. Вы сможете выбрать ЕГЭ со следующего года."

func discardDraft(tx EventTx) (Registration, error) {
	if _, err := tx.SaveRegistration(Registration{Step: "complete", Subjects: []string{}}); err != nil {
		return Registration{}, err
	}
	return tx.Registration()
}
