package app

import (
	"context"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

type ResultKey struct {
	Exam    domain.Exam
	Subject string
}

type ReportTx interface {
	SaveResult(domain.Result) (changed bool, err error)
	RemoveSubscription(ResultKey) error
	NotifyChanges([]ResultKey) error
}

type ReportStore interface {
	// ForCurrentJob проверяет аренду, ревизию профиля и подписку под блокировкой.
	// Для актуального задания привязывает записи к аккаунту и году получения в регионе.
	// Изменения обработчика и задания фиксируются вместе или откатываются при ошибке.
	ForCurrentJob(context.Context, Job, time.Time, func(ReportTx) error) error
}

type Reports struct{ Store ReportStore }

func (r Reports) Record(ctx context.Context, job Job, report domain.Report) error {
	return r.Store.ForCurrentJob(ctx, job, report.ReceivedAt, func(tx ReportTx) error {
		var changes []ResultKey
		for _, result := range report.Results {
			key := ResultKey{Exam: result.Exam, Subject: result.Subject}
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
		if len(changes) == 0 {
			return nil
		}
		return tx.NotifyChanges(changes)
	})
}
