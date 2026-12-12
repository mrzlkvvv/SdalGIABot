package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

var fieldNames = map[string]string{
	"last_name": "Фамилия", "first_name": "Имя", "patronymic": "Отчество",
	"passport": "Номер паспорта", "registration_code": "Код регистрации", "region": "Регион",
}

func ProfileFieldName(field string) string { return fieldNames[field] }

func profileFields(program domain.Program) []string {
	fields := []string{"region", "last_name", "first_name"}
	if program == domain.Grade9 {
		return append(fields, "patronymic", "passport")
	}
	return append(fields, "registration_code")
}

func personalField(p *domain.Profile, field string) *string {
	switch field {
	case "last_name":
		return &p.LastName
	case "first_name":
		return &p.FirstName
	case "patronymic":
		return &p.Patronymic
	case "passport":
		return &p.PassportNumber
	case "registration_code":
		return &p.RegistrationCode
	}
	return nil
}

func fieldValue(p domain.Profile, field string) string {
	if field == "region" {
		switch p.Region {
		case domain.RegionNovosibirsk:
			return "Новосибирская область"
		case 0:
			return "не указан"
		default:
			return "Другой регион"
		}
	}
	value := *personalField(&p, field)
	if value == "" {
		return "не указано"
	}
	if field == "passport" || field == "registration_code" {
		return "••" + value[max(0, len(value)-4):]
	}
	return value
}

func pauseReason(s Registration) string {
	if s.Profile.Region == 0 {
		return "Укажите регион."
	}
	if s.Profile.Region != domain.RegionNovosibirsk {
		return "Пока поддерживается только Новосибирская область."
	}
	for _, key := range profileFields(s.Program) {
		if key != "region" && key != "patronymic" && *personalField(&s.Profile, key) == "" {
			return "Заполните поле «" + fieldNames[key] + "»."
		}
	}
	return ""
}

func profileMessage(s Registration) Message {
	lines := []string{fmt.Sprintf("%d-й класс", s.Program)}
	for _, field := range profileFields(s.Program) {
		lines = append(lines, fieldNames[field]+" — "+fieldValue(s.Profile, field))
	}
	status := "Автоматическое обновление результатов приостановлено. Нет действующих подписок."
	if reason := pauseReason(s); reason != "" {
		status = "Автоматическое обновление результатов приостановлено. " + reason + " Нажмите «Изменить данные»."
	} else if s.Active {
		status = "🟢 Автоматическое обновление результатов активно"
	}
	var actions []Action
	if s.Program == domain.Grade9 {
		actions = append(actions, Action{Name: "transfer"})
	}
	actions = append(actions, Action{Name: "profile_fields"}, Action{Name: RequestDeletion}, Action{Name: "home"})
	return Message{Text: strings.Join(lines, "\n") + "\n\n" + status, Actions: actions}
}

func profileAction(tx EventTx, s Registration, a Action) error {
	fields := profileFields(s.Program)
	if a.Name == "profile_fields" || a.Name == "fields_back" {
		msg := Message{Text: "Какие данные изменить?"}
		for _, key := range fields {
			msg.Actions = append(msg.Actions, Action{Name: "field", Value: key})
		}
		msg.Actions = append(msg.Actions, Action{Name: "profile"})
		return tx.Reply(msg)
	}
	key := a.Value
	revision := strconv.FormatInt(s.Profile.Revision, 10)
	if !slices.Contains(fields, key) || (a.Name != "field" && a.MenuID != revision) {
		return tx.Reply(profileMessage(s))
	}
	switch a.Name {
	case "field":
		return tx.Reply(Message{Text: fieldNames[key] + " — " + fieldValue(s.Profile, key), Actions: []Action{
			{Name: "change", Value: key, MenuID: revision}, {Name: "clear", Value: key, MenuID: revision}, {Name: "fields_back"},
		}})
	case "clear":
		if key == "region" {
			s.Profile.Region = 0
		} else {
			*personalField(&s.Profile, key) = ""
		}
		return saveProfile(tx, s.Profile)
	default:
		if _, err := tx.SaveRegistration(Registration{Step: "edit_" + key, Subjects: []string{}}); err != nil {
			return err
		}
		return tx.Reply(editPrompt(s, key))
	}
}

func editPrompt(s Registration, key string) Message {
	s.Step = key
	msg := stepPrompt(s)
	msg.Actions = nil
	if key == "region" {
		revision := strconv.FormatInt(s.Profile.Revision, 10)
		msg.Actions = []Action{{Name: "set_region", Value: "54", MenuID: revision}, {Name: "set_region", Value: "other", MenuID: revision}}
	}
	msg.Actions = append(msg.Actions, Action{Name: "field_back", Value: key})
	return msg
}

func editProfile(tx EventTx, s Registration, event Event) error {
	key := strings.TrimPrefix(s.Step, "edit_")
	a := event.Action
	switch a.Name {
	case "profile", "home", "subjects", "years", "field_back", "profile_fields", "field":
		current, err := discardDraft(tx)
		if err != nil {
			return err
		}
		if a.Name == "field_back" {
			event.Action = Action{Name: "field", Value: key}
		}
		return navigate(tx, current, event)
	case "set_region":
		if key == "region" && a.MenuID == strconv.FormatInt(s.Profile.Revision, 10) && (a.Value == "54" || a.Value == "other") {
			s.Profile.Region = domain.RegionOther
			if a.Value == "54" {
				s.Profile.Region = domain.RegionNovosibirsk
			}
			return saveProfile(tx, s.Profile)
		}
	case "text":
		if key != "region" {
			s.Step = key
			warning := advance(&s, a)
			if warning == "" {
				return saveProfile(tx, s.Profile)
			}
			msg := editPrompt(s, key)
			msg.Text = warning + "\n\n" + msg.Text
			return tx.Reply(msg)
		}
	}
	return tx.Reply(editPrompt(s, key))
}

func saveProfile(tx EventTx, p domain.Profile) error {
	if err := tx.UpdateProfile(p); err != nil {
		return err
	}
	current, err := discardDraft(tx)
	if err != nil {
		return err
	}
	return tx.Reply(profileMessage(current))
}
