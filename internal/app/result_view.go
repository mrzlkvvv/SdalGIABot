package app

import (
	"fmt"
	"strings"

	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

type ResultRow struct {
	Year   int
	Exam   domain.Exam
	Name   string
	Score  *uint32
	Grade  *int16
	Passed *bool
}

func showResults(tx EventTx, s Registration, notification string) error {
	rows, err := tx.Results(notification)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		text := "Первая проверка в очереди."
		if s.Checked {
			text = "Результатов пока нет. Я сообщу, когда они появятся."
		}
		if notification != "" {
			text = "Это уведомление недоступно."
		}
		return tx.Reply(Message{Text: text})
	}
	var lines []string
	for _, row := range rows {
		program := "ОГЭ"
		if row.Exam == domain.EGE || row.Exam == domain.Essay {
			program = "ЕГЭ"
		}
		var values []string
		if row.Score != nil {
			values = append(values, fmt.Sprintf("%d б.", *row.Score))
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
		lines = append(lines, fmt.Sprintf("%s · %d\n%s — %s", program, row.Year, row.Name, strings.Join(values, ", ")))
	}
	return tx.Reply(Message{Text: strings.Join(lines, "\n\n")})
}
