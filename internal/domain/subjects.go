package domain

import (
	"errors"
	"slices"
)

var ErrNoSubjects = errors.New("no subjects selected")

func (p Program) RequiredSubjects() []string {
	switch p {
	case Grade9:
		return []string{"russian", "math"}
	case Grade11:
		return []string{"russian"}
	default:
		return nil
	}
}

func (p Program) Electives(subjects []string) []string {
	required := p.RequiredSubjects()
	return slices.DeleteFunc(slices.Clone(subjects), func(key string) bool { return slices.Contains(required, key) })
}

func ValidateSelection(program Program, subjects []string) error {
	if program != Grade9 && program != Grade11 {
		return errors.New("unknown program")
	}
	if len(subjects) == 0 {
		return ErrNoSubjects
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
