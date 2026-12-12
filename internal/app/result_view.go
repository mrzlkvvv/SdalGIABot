package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

const (
	checkingResults = "Проверяю результаты в НИМРО…"
	noResults       = "Результатов пока нет. Я сообщу, когда они появятся."
)

type ResultRow struct {
	Year   int
	Exam   domain.Exam
	Name   string
	Score  *uint32
	Grade  *int16
	Passed *bool
}

func subjectList(s Registration) Message {
	return Message{Text: "Ваши предметы\n" + automaticNote(s.Program), Subjects: s.Program.Electives(s.Subjects), Actions: []Action{{Name: EditSubjects}, {Name: "home"}}}
}

func navigate(tx EventTx, s Registration, event Event) error {
	back := []Action{{Name: "home"}}
	switch event.Action.Name {
	case "subjects":
		return tx.Reply(subjectList(s))
	case "profile":
		return tx.Reply(profileMessage(s))
	case "field", "profile_fields", "change", "clear", "fields_back":
		return profileAction(tx, s, event.Action)
	case "years":
		years, err := tx.ResultYears()
		if err != nil {
			return err
		}
		msg := Message{Text: "Результаты\n\nВыберите год.", EditID: event.MessageID}
		if len(years) == 0 {
			msg.Text = emptyResults(s)
		}
		for _, year := range years {
			msg.Actions = append(msg.Actions, Action{Name: "year", Value: strconv.Itoa(year)})
		}
		msg.Actions = append(msg.Actions, back...)
		return tx.Reply(msg)
	default:
		return showResults(tx, s, event)
	}
}

func pausedChecks(s Registration) string {
	if s.Step != "complete" {
		return ""
	}
	if reason := pauseReason(s); reason != "" {
		return "Проверки приостановлены. " + reason + " Откройте «Профиль» → «Изменить данные»."
	}
	if !s.Active {
		return "Проверки приостановлены. Нет действующих подписок."
	}
	return ""
}

func emptyResults(s Registration) string {
	if status := pausedChecks(s); status != "" {
		return status
	}
	if s.Checked {
		return noResults
	}
	return checkingResults
}

func showResults(tx EventTx, s Registration, event Event) error {
	action := event.Action
	msg := Message{MainMenu: true}
	var notification string
	var year, page int
	switch action.Name {
	case OpenResults:
		notification = action.Value
		msg = Message{Actions: []Action{{Name: "years"}, {Name: "home"}}}
	case "year", "prev", "next":
		rawYear, rawPage, _ := strings.Cut(action.Value, ".")
		year, _ = strconv.Atoi(rawYear)
		if rawPage != "" {
			page, _ = strconv.Atoi(rawPage)
		}
		if year < 1 || year > 9999 || page < 0 {
			return tx.Reply(Message{Text: "Эта страница недоступна.", MainMenu: true})
		}
		msg = Message{EditID: event.MessageID}
	}
	rows, err := tx.Results(notification, year)
	if err != nil {
		return err
	}
	if year != 0 {
		const size = 5
		last := max(len(rows)-1, 0) / size
		page = min(page, last)
		if page > 0 {
			msg.Actions = append(msg.Actions, Action{Name: "prev", Value: fmt.Sprintf("%d.%d", year, page-1)})
		}
		if page < last {
			msg.Actions = append(msg.Actions, Action{Name: "next", Value: fmt.Sprintf("%d.%d", year, page+1)})
		}
		msg.Actions = append(msg.Actions, Action{Name: "years"}, Action{Name: "home"})
		rows = rows[page*size : min(len(rows), (page+1)*size)]
	}
	msg.Text = formatResults(rows)
	if len(rows) == 0 {
		msg.Text = emptyResults(s)
		if notification != "" {
			msg.Text = "Это уведомление недоступно."
		}
	}
	if msg.MainMenu && len(rows) > 0 {
		if status := pausedChecks(s); status != "" {
			msg.Text += "\n\n" + status
		}
	}
	return tx.Reply(msg)
}

func registrationResults(year int, results []domain.Result) Message {
	if len(results) == 0 {
		return Message{Text: noResults, MainMenu: true}
	}
	rows := make([]ResultRow, 0, len(results))
	for _, r := range results {
		rows = append(rows, ResultRow{Year: year, Exam: r.Exam, Name: r.ProviderSubject, Score: r.Score, Grade: r.Grade, Passed: r.Passed})
	}
	return Message{Text: formatResults(rows), MainMenu: true}
}

func formatResults(rows []ResultRow) string {
	var lines []string
	var previous string
	for _, row := range rows {
		program := "ОГЭ"
		if row.Exam == domain.EGE || row.Exam == domain.Essay {
			program = "ЕГЭ"
		}
		header := fmt.Sprintf("%s · %d", program, row.Year)
		if previous != header {
			if previous != "" {
				lines = append(lines, "")
			}
			lines = append(lines, header)
			previous = header
		}
		lines = append(lines, row.Name+" — "+row.value())
	}
	return strings.Join(lines, "\n")
}

func (row ResultRow) value() string {
	if row.Exam == domain.OGE && row.Grade != nil && row.Score != nil {
		return fmt.Sprintf("%d (%s)", *row.Grade, points(*row.Score))
	}
	var values []string
	if row.Score != nil {
		values = append(values, points(*row.Score))
	}
	if row.Grade != nil {
		values = append(values, fmt.Sprintf("оценка %d", *row.Grade))
	}
	if row.Passed != nil {
		status := "незачёт"
		if *row.Passed {
			status = "зачёт"
		}
		values = append(values, status)
	}
	return strings.Join(values, ", ")
}

func points(n uint32) string {
	word := "баллов"
	if n%100 < 11 || n%100 > 14 {
		switch n % 10 {
		case 1:
			word = "балл"
		case 2, 3, 4:
			word = "балла"
		}
	}
	return fmt.Sprintf("%d %s", n, word)
}
