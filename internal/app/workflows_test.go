package app

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

type memoryRegistration struct {
	state     Registration
	handled   string
	replies   []Message
	completed bool
}

func (m *memoryRegistration) Once(_ context.Context, _ Address, id string, handle func(EventTx) error) error {
	if m.handled == id {
		return nil
	}
	if err := handle(m); err != nil {
		return err
	}
	m.handled = id
	return nil
}
func (m *memoryRegistration) OnceExisting(ctx context.Context, sender Address, id string, handle func(EventTx) error) error {
	return m.Once(ctx, sender, id, handle)
}
func (m *memoryRegistration) SetDeletionPending(pending bool) (string, error) {
	m.state.DeletionToken = ""
	if pending {
		m.state.DeletionToken = "token"
	}
	return m.state.DeletionToken, nil
}
func (m *memoryRegistration) DeleteAccount() error                { m.state = Registration{}; return nil }
func (m *memoryRegistration) Registration() (Registration, error) { return m.state, nil }
func (m *memoryRegistration) SaveRegistration(s Registration) (Registration, error) {
	m.state = s
	return s, nil
}
func (m *memoryRegistration) ResultYears() ([]int, error)              { return nil, nil }
func (m *memoryRegistration) Results(string, int) ([]ResultRow, error) { return nil, nil }
func (m *memoryRegistration) CompleteRegistration([]string, domain.Exam) error {
	m.completed = true
	return nil
}
func (m *memoryRegistration) UpdateProfile(p domain.Profile) error { m.state.Profile = p; return nil }
func (m *memoryRegistration) UpdateSubjects(_ domain.Program, _ int16, subjects []string) error {
	m.state.Subjects = subjects
	m.state.Step = "complete"
	m.state.EditingSubjects = false
	return nil
}
func (m *memoryRegistration) Reply(msg Message) error { m.replies = append(m.replies, msg); return nil }

func TestEmptySelectionAndRepeatedConfirmation(t *testing.T) {
	store := &memoryRegistration{state: Registration{Step: "subjects", MenuID: "m", Program: domain.Grade9}}
	event := Event{ID: "1", Action: Action{Name: ConfirmSubjects, MenuID: "m"}}
	for range 2 {
		if err := (Conversation{Store: store}).ApplyOnce(context.Background(), event); err != nil {
			t.Fatal(err)
		}
	}
	if store.completed || len(store.replies) != 1 || store.replies[0].Text != "Выберите хотя бы один предмет." {
		t.Fatalf("completed=%t replies=%v", store.completed, store.replies)
	}
}

type memoryReport struct {
	removed, notified []ResultKey
	saved             int
}

func (m *memoryReport) ForCurrentJob(_ context.Context, job Job, _ time.Time, apply func(Job, ReportTx) error) (bool, error) {
	err := apply(job, m)
	return err == nil, err
}
func (m *memoryReport) SaveResult(r domain.Result) (bool, error) {
	m.saved++
	return r.Subject != "unchanged", nil
}
func (m *memoryReport) RemoveSubscription(k ResultKey) error {
	m.removed = append(m.removed, k)
	return nil
}
func (m *memoryReport) CreateNotification(keys []ResultKey) (string, error) {
	m.notified = append(m.notified, keys...)
	return "notification", nil
}
func (m *memoryReport) Reply(Message) error          { return nil }
func (m *memoryReport) Finish(time.Time, bool) error { return nil }

func TestReportRetainsEGESubscriptionsAndGroupsChanges(t *testing.T) {
	grade := int16(5)
	passed := true
	score := uint32(77)
	store := &memoryReport{}
	report := domain.Report{Results: []domain.Result{
		{Exam: domain.EGE, Subject: "math_base", Grade: &grade},
		{Exam: domain.Essay, Subject: "essay", Passed: &passed, Score: &score},
		{Exam: domain.EGE, Subject: "unchanged", Score: &score},
	}}
	outcome, err := (Reports{Store: store}).Record(context.Background(), Job{}, report)
	if err != nil {
		t.Fatal(err)
	}
	if !outcome.Applied || !outcome.Changed {
		t.Fatalf("unexpected report outcome: %+v", outcome)
	}
	essay := ResultKey{Exam: domain.Essay, Subject: "essay"}
	if store.saved != 3 || !slices.Equal(store.removed, []ResultKey{essay}) ||
		!slices.Equal(store.notified, []ResultKey{{Exam: domain.EGE, Subject: "math_base"}, essay}) {
		t.Fatalf("unexpected report effects: %+v", store)
	}
}
