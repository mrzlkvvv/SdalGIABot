package domain

import (
	"errors"
	"slices"
)

var (
	ErrNoSubjects      = errors.New("no subjects selected")
	ErrRussianRequired = errors.New("grade 11 selection must include Russian")
)

func ValidateSelection(program Program, subjects []string) error {
	if program != Grade9 && program != Grade11 {
		return errors.New("unknown program")
	}
	if len(subjects) == 0 {
		return ErrNoSubjects
	}
	if program == Grade11 && !slices.Contains(subjects, "russian") {
		return ErrRussianRequired
	}
	return nil
}

// CompletesSubscription определяет, прекращаются ли проверки после получения результата.
func (r Result) CompletesSubscription() bool {
	switch r.Exam {
	case OGE:
		return r.Grade != nil && *r.Grade >= 3
	case Interview, Essay:
		return r.Passed != nil && *r.Passed
	default:
		return false
	}
}

type Subject struct{ Key, Name string }

func Subjects(program Program) []Subject {
	list := []Subject{{"russian", "Русский язык"}}
	switch program {
	case Grade9:
		list = append(list, Subject{"math", "Математика"})
	case Grade11:
		list = append(list, Subject{"math_base", "Математика · база"}, Subject{"math_profile", "Математика · профиль"})
	default:
		return nil
	}
	list = append(list, []Subject{
		{"physics", "Физика"}, {"chemistry", "Химия"}, {"biology", "Биология"}, {"geography", "География"},
		{"history", "История"}, {"social_studies", "Обществознание"}, {"literature", "Литература"}, {"informatics", "Информатика"},
		{"english", "Английский"}, {"german", "Немецкий"}, {"french", "Французский"}, {"spanish", "Испанский"},
	}...)
	if program == Grade11 {
		list = append(list, Subject{"chinese", "Китайский"})
	}
	return list
}
