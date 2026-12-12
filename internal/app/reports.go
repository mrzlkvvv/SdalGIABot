package app

import (
	"context"
	"errors"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

var ErrAnnualProgramConflict = errors.New("another exam program is already recorded for the year")

const OpenResults = "open_results"

type ResultKey struct {
	Exam    domain.Exam `json:"exam_type"`
	Subject string      `json:"subject"`
}

type ReportTx interface {
	ResultYear() int
	SaveResult(domain.Result) (changed bool, err error)
	RemoveSubscription(ResultKey) error
	CreateNotification([]ResultKey) (string, error)
	Reply(Message) error
	Finish(next time.Time, fanout bool) error
}

type ReportStore interface {
	// ForCurrentJob проверяет аренду, ревизию профиля и подписку под блокировкой.
	// Для актуального задания привязывает записи к аккаунту и году получения в регионе.
	// Изменения обработчика и задания фиксируются вместе или откатываются при ошибке.
	ForCurrentJob(context.Context, Job, time.Time, func(Job, ReportTx) error) (applied bool, err error)
}

type Reports struct {
	Store                                           ReportStore
	ProbeInterval, PendingInterval, RefreshInterval time.Duration
}

type ReportOutcome struct {
	Applied bool
	Changed bool
}

func (r Reports) Record(ctx context.Context, job Job, report domain.Report) (ReportOutcome, error) {
	var changed bool
	applied, err := r.Store.ForCurrentJob(ctx, job, report.ReceivedAt, func(current Job, tx ReportTx) error {
		var changes []ResultKey
		var foundSubject bool
		subject := ResultKey{Exam: current.Exam, Subject: current.Subject}
		for _, result := range report.Results {
			key := ResultKey{Exam: result.Exam, Subject: result.Subject}
			foundSubject = foundSubject || key == subject
			changed, err := tx.SaveResult(result)
			if err != nil {
				return err
			}
			if changed {
				changes = append(changes, key)
			}
			if result.CompletesSubscription() {
				if err := tx.RemoveSubscription(key); err != nil {
					return err
				}
			}
		}
		// Проверки после редактирования профиля тоже приоритетные, но требуют подписку.
		if current.Kind == "registration" && !current.RequiresSubscription {
			if err := tx.Reply(registrationResults(tx.ResultYear(), report.Results)); err != nil {
				return err
			}
		} else if len(changes) > 0 {
			id, err := tx.CreateNotification(changes)
			if err != nil {
				return err
			}
			if err := tx.Reply(Message{
				Text:    "Ваши результаты обновились",
				Actions: []Action{{Name: OpenResults, Value: id}},
			}); err != nil {
				return err
			}
		}

		next, fanout := r.nextAttempt(current.Kind, report.ReceivedAt, foundSubject)
		if err := tx.Finish(next, fanout); err != nil {
			return err
		}
		changed = len(changes) > 0
		return nil
	})
	if err != nil {
		return ReportOutcome{}, err
	}
	return ReportOutcome{Applied: applied, Changed: applied && changed}, nil
}

func (r Reports) nextAttempt(kind string, receivedAt time.Time, foundSubject bool) (time.Time, bool) {
	if kind == "registration" {
		return receivedAt.Add(r.ProbeInterval), false
	}
	if foundSubject {
		return receivedAt.Add(r.RefreshInterval), kind == "probe"
	}
	if kind == "check" {
		return receivedAt.Add(r.PendingInterval), false
	}
	return time.Time{}, false
}
