package domain

import "time"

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

// A nil value distinguishes a missing field from a zero score or an unsuccessful exam.
type Result struct {
	Exam                     Exam
	Subject, ProviderSubject string
	Score                    *uint32
	Grade                    *int16
	Passed                   *bool
}

type Report struct {
	ReceivedAt time.Time
	Results    []Result
}
