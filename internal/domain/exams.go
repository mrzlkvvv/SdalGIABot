package domain

import (
	"fmt"
	"time"
)

type Program int16

const (
	Grade9  Program = 9
	Grade11 Program = 11
)

type Exam string

const (
	OGE       Exam = "oge"
	EGE       Exam = "ege"
	Interview Exam = "final_interview"
	Essay     Exam = "final_essay"
)

func (p Program) MainExam() Exam {
	switch p {
	case Grade9:
		return OGE
	case Grade11:
		return EGE
	default:
		return ""
	}
}

func (e Exam) AutomaticSubject() string {
	switch e {
	case Interview:
		return "interview"
	case Essay:
		return "essay"
	default:
		return ""
	}
}

type Profile struct {
	AccountID                        string
	Revision                         int64
	Program                          Program
	Region                           int16
	FirstName, LastName, Patronymic  string
	PassportNumber, RegistrationCode string
}

type Subscription struct {
	ID, AccountID, Provider             string
	Exam                                Exam
	Subject                             string
	Region                              int16
	CreatedAt, ExpiresAt, NextAttemptAt time.Time
}

// SubscriptionExpiry возвращает календарную годовщину подписки в UTC.
func SubscriptionExpiry(createdAt time.Time) time.Time {
	start := createdAt.UTC()
	expiry := start.AddDate(1, 0, 0)
	if expiry.Month() != start.Month() {
		return expiry.AddDate(0, 0, -1)
	}
	return expiry
}

// A nil value distinguishes a missing field from a zero score or an unsuccessful exam.
type Result struct {
	Exam                     Exam
	Subject, ProviderSubject string
	Score                    *uint32
	Grade                    *int16
	Passed                   *bool
}

func (r Result) ValidPayload() bool {
	validGrade := r.Grade != nil && *r.Grade >= 2 && *r.Grade <= 5
	switch r.Exam {
	case OGE:
		return r.Score != nil && validGrade && r.Passed == nil
	case EGE:
		if r.Passed != nil || (r.Score != nil && *r.Score > 100) {
			return false
		}
		if r.Subject == "math_base" {
			return validGrade
		}
		return r.Score != nil && r.Grade == nil
	case Interview, Essay:
		return r.Score != nil && r.Grade == nil && r.Passed != nil
	default:
		return false
	}
}

type Report struct {
	ReceivedAt time.Time
	Results    []Result
}

var novosibirskZone, novosibirskZoneErr = time.LoadLocation("Asia/Novosibirsk")

func ResultYear(region int16, receivedAt time.Time) (int, error) {
	if region != RegionNovosibirsk {
		return 0, fmt.Errorf("unknown time zone for region %d", region)
	}
	if novosibirskZoneErr != nil {
		return 0, novosibirskZoneErr
	}
	return receivedAt.In(novosibirskZone).Year(), nil
}
