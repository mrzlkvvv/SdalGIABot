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
