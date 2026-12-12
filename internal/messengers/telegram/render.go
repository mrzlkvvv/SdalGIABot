package telegram

import (
	"slices"
	"strings"

	"github.com/go-telegram/bot/models"
	"github.com/mrzlkvvv/SdalGIABot/internal/app"
	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

const (
	statsButton    = "📊 Статистика"
	resultsButton  = "📚 Результаты"
	subjectsButton = "📝 Предметы"
	profileButton  = "👤 Профиль"
)

var subjectNames = func() map[string]string {
	names := make(map[string]string)
	for _, program := range []domain.Program{domain.Grade9, domain.Grade11} {
		for _, subject := range domain.Subjects(program) {
			names[subject.Key] = subject.Name
		}
	}
	return names
}()

func renderFor(msg app.Message, admin bool) (string, models.ReplyMarkup) {
	text := msg.Text
	if len(msg.Subjects) > 0 {
		var selected []string
		for _, key := range msg.Subjects {
			name := subjectNames[key]
			if name == "" {
				name = key
			}
			selected = append(selected, name)
		}
		text += "\n\nВыбрано · " + strings.Join(selected, ", ")
	}
	if msg.RemoveKeyboard {
		return text, &models.ReplyKeyboardRemove{RemoveKeyboard: true}
	}
	if msg.MainMenu {
		keyboard := [][]models.KeyboardButton{{{Text: resultsButton}, {Text: subjectsButton}, {Text: profileButton}}}
		if admin {
			keyboard = append(keyboard, []models.KeyboardButton{{Text: statsButton}})
		}
		return text, &models.ReplyKeyboardMarkup{ResizeKeyboard: true, IsPersistent: true, Keyboard: keyboard}
	}
	// Администратору не требуется регистрироваться как ученику.
	if admin && len(msg.Actions) > 0 && msg.Actions[0].Name == "grade" {
		msg.Actions = append(slices.Clone(msg.Actions), app.Action{Name: app.Statistics})
	}
	if len(msg.Actions) == 0 {
		return text, nil
	}
	var rows [][]models.InlineKeyboardButton
	canPair := false
	for _, a := range msg.Actions {
		var label string
		paired := false
		switch a.Name {
		case app.Statistics:
			label = statsButton
			if a.MenuID == "prev" {
				label = "← " + a.Value
				paired = true
			}
			if a.MenuID == "next" {
				label = a.Value + " →"
				paired = true
			}
		case app.RequestCleanup:
			label = "🗑 Удалить без результатов (" + a.MenuID + ")"
		case "transfer":
			label = "Теперь сдаю ЕГЭ"
		case app.EditSubjects:
			label = "Изменить предметы"
		case app.SaveSubjects:
			label = "Сохранить"
		case app.RequestDeletion:
			label = "Удалить аккаунт"
		case app.ConfirmDeletion, app.ConfirmCleanup:
			label = "Удалить"
		case app.CancelCleanup, app.CancelDeletion, "cancel_transfer", app.CancelSubjects:
			label = "Отмена"
		case "home":
			label = "На главную"
		case "years":
			label = "Все годы"
		case "year":
			label = a.Value
			paired = true
		case "next":
			label = "Далее →"
			paired = true
		case "prev":
			label = "← Назад"
			paired = true
		case "grade":
			label = a.Value + "-й"
			paired = true
		case "profile_fields":
			label = "Изменить данные"
		case "field":
			label = app.ProfileFieldName(a.Value)
		case "profile", "field_back", "fields_back":
			label = "Назад"
		case "change":
			label = "Изменить"
		case "clear":
			label = "Очистить"
		case "region", "set_region":
			label = "Новосибирская область"
			if a.Value != "54" {
				label = "Другой регион"
			}
		case "skip":
			label = "Нет отчества"
		case "toggle":
			label = subjectNames[a.Value]
			if slices.Contains(msg.Subjects, a.Value) {
				label = "✓ " + label
			}
			paired = len([]rune(subjectNames[a.Value])) <= 14
		case app.ConfirmSubjects:
			label = "Подтвердить"
		case app.OpenResults:
			label = "Открыть результаты"
		default:
			continue
		}
		button := models.InlineKeyboardButton{Text: label, CallbackData: strings.Join([]string{a.Name, a.Value, a.MenuID}, "|")}
		last := len(rows) - 1
		if paired && canPair {
			canPair = false
			rows[last] = append(rows[last], button)
		} else {
			canPair = paired
			rows = append(rows, []models.InlineKeyboardButton{button})
		}
	}
	return text, &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}
