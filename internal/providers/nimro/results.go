package nimro

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/mrzlkvvv/SdalGIABot/internal/app"
	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

type resultColumns struct {
	subject, score, grade, status int
}

type tableRow struct {
	cells  []string
	header bool
	body   bool
}

func parseResults(reader io.Reader, program domain.Program) ([]domain.Result, error) {
	page, err := html.Parse(reader)
	if err != nil {
		return nil, fmt.Errorf("%w: nimro HTML: %w", app.ErrReportFormat, err)
	}

	var results []domain.Result
	var recognized, empty bool
	seen := make(map[app.ResultKey]bool)
	for node := range page.Descendants() {
		switch node.DataAtom {
		case atom.Table:
			items, found, err := parseTable(node, program)
			if err != nil {
				return nil, err
			}
			recognized = recognized || found
			for _, result := range items {
				key := app.ResultKey{Exam: result.Exam, Subject: result.Subject}
				if seen[key] {
					return nil, fmt.Errorf("%w: repeated nimro subject", app.ErrReportFormat)
				}
				seen[key] = true
				results = append(results, result)
			}
		case atom.P, atom.Div, atom.Td:
			empty = empty || isEmptyMessage(nodeText(node))
		}
	}
	if !recognized && !empty {
		return nil, fmt.Errorf("%w: nimro result table or empty response marker not found", app.ErrReportFormat)
	}
	return results, nil
}

func parseTable(table *html.Node, program domain.Program) ([]domain.Result, bool, error) {
	rows := tableRows(table)
	columns, header := findColumns(rows)
	legacy := header == -1 && program == domain.Grade9 && hasLegacyRows(rows)
	if header == -1 && !legacy {
		return nil, false, nil
	}
	if legacy {
		columns = resultColumns{subject: 0, score: 2, grade: 3, status: 3}
	}

	var results []domain.Result
	for i := header + 1; i < len(rows); i++ {
		row := rows[i]
		if row.header || (legacy && !row.body) || (len(row.cells) == 1 && isEmptyMessage(row.cells[0])) {
			continue
		}
		result, err := parseResult(program, columns, row.cells)
		if err != nil {
			return nil, true, fmt.Errorf("%w: nimro row %d: %s", app.ErrReportFormat, i+1, err)
		}
		results = append(results, result)
	}
	return results, true, nil
}

func tableRows(table *html.Node) []tableRow {
	var rows []tableRow
	for row := range table.Descendants() {
		if row.DataAtom != atom.Tr || (row.Parent != table && row.Parent.Parent != table) {
			continue
		}
		entry := tableRow{header: true, body: row.Parent.DataAtom == atom.Tbody}
		for cell := range row.ChildNodes() {
			if cell.DataAtom == atom.Td || cell.DataAtom == atom.Th {
				entry.header = entry.header && cell.DataAtom == atom.Th
				entry.cells = append(entry.cells, nodeText(cell))
			}
		}
		if len(entry.cells) > 0 {
			rows = append(rows, entry)
		}
	}
	return rows
}

func nodeText(node *html.Node) string {
	var text strings.Builder
	for child := range node.Descendants() {
		if child.Type == html.TextNode {
			text.WriteString(child.Data)
		}
	}
	return strings.Join(strings.Fields(text.String()), " ")
}

func findColumns(rows []tableRow) (resultColumns, int) {
	for i, row := range rows {
		columns := resultColumns{subject: -1, score: -1, grade: -1, status: -1}
		for col, cell := range row.cells {
			switch normalize(cell) {
			case "предмет", "наименование предмета", "экзамен":
				columns.subject = col
			case "балл", "баллы", "первичный балл":
				if columns.score < 0 {
					columns.score = col
				}
			case "тестовый балл", "тестовые баллы":
				columns.score = col
			case "оценка", "отметка":
				columns.grade = col
			case "зачет", "зачет/незачет", "результат":
				columns.status = col
			}
		}
		if columns.subject >= 0 && (columns.score >= 0 || columns.grade >= 0 || columns.status >= 0) {
			return columns, i
		}
	}
	return resultColumns{}, -1
}

func hasLegacyRows(rows []tableRow) bool {
	for _, row := range rows {
		if row.header || !row.body || len(row.cells) != 4 {
			continue
		}
		_, subject := examSubject(domain.Grade9, row.cells[0])
		if !strings.HasPrefix(subject, "unknown:") {
			return true
		}
	}
	return false
}

func isEmptyMessage(text string) bool {
	switch strings.TrimSuffix(normalize(text), ".") {
	case "результаты не найдены", "нет результатов", "результатов пока нет":
		return true
	default:
		return false
	}
}

func parseResult(program domain.Program, columns resultColumns, cells []string) (domain.Result, error) {
	name := cellAt(cells, columns.subject)
	if name == "" {
		return domain.Result{}, fmt.Errorf("subject is missing")
	}
	exam, subject := examSubject(program, name)
	result := domain.Result{Exam: exam, Subject: subject, ProviderSubject: name}
	mark := cellAt(cells, columns.grade)
	status := cellAt(cells, columns.status)
	if mark == "" {
		mark = status
	}

	var err error
	score := cellAt(cells, columns.score)
	optionalScore := exam == domain.EGE && subject == "math_base"
	if !optionalScore || (score != "" && score != "-" && score != "—") {
		result.Score, err = parseScore(score)
		if err != nil {
			return domain.Result{}, err
		}
	}

	switch {
	case exam == domain.OGE || optionalScore:
		result.Grade, err = parseGrade(mark)
	case exam == domain.Interview || exam == domain.Essay:
		if status == "" {
			status = mark
		}
		result.Passed, err = parsePass(status)
	}
	if err != nil {
		return domain.Result{}, err
	}
	if !result.ValidPayload() {
		return domain.Result{}, fmt.Errorf("result values do not match the exam format")
	}
	return result, nil
}

func cellAt(cells []string, index int) string {
	if index < 0 || index >= len(cells) {
		return ""
	}
	return cells[index]
}

func parseScore(value string) (*uint32, error) {
	score, err := strconv.ParseUint(value, 10, 32)
	if err != nil {
		return nil, fmt.Errorf("missing or invalid score")
	}
	value32 := uint32(score)
	return &value32, nil
}

func parseGrade(value string) (*int16, error) {
	grade, err := strconv.ParseInt(value, 10, 16)
	if err != nil {
		return nil, fmt.Errorf("missing or invalid grade")
	}
	value16 := int16(grade)
	return &value16, nil
}

func parsePass(value string) (*bool, error) {
	var passed bool
	switch normalize(value) {
	case "зачет", "зачтено":
		passed = true
	case "незачет", "не зачтено":
	default:
		return nil, fmt.Errorf("missing or invalid pass status")
	}
	return &passed, nil
}
