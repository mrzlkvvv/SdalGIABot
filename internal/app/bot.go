package app

import (
	"context"
	"errors"
	"time"
)

type Address struct {
	Service    string
	ExternalID int64
}

// Action описывает действие пользователя после декодирования в адаптере мессенджера.
type Action struct {
	Name   string
	Value  string
	MenuID string
}

type Event struct {
	MessageID int
	ID        string
	Sender    Address
	Action    Action
}

// Message описывает ответ пользователю. Адаптер выбирает клавиатуру и формат доставки.
type Message struct {
	RemoveKeyboard bool
	MainMenu       bool
	EditID         int
	Text           string
	Actions        []Action
	Subjects       []string
}

type Delivery struct {
	ID, ClaimID, AccountID string
	Recipient              Address
	Message                Message
}

type Inbox interface {
	// ApplyOnce commits the state transition, event ID and pending reply together.
	ApplyOnce(context.Context, Event) error
}

// Messenger translates private platform events into Event and renders outgoing Message.
type Messenger interface {
	Service() string
	// Receive acknowledges an event only after the inbox has committed it.
	Receive(context.Context, Inbox) error
	Send(context.Context, Address, Message) error
}

type Outbox interface {
	ClaimDelivery(ctx context.Context, service string, lease time.Duration) (*Delivery, error)
	MarkSent(context.Context, Delivery) error
	RetryDelivery(context.Context, Delivery, time.Time) error
	DeleteBlockedAccount(ctx context.Context, accountID string) error
}

type Bot struct {
	Inbox      Inbox
	Outbox     Outbox
	Messengers []Messenger
}

var ErrBlocked = errors.New("messenger blocked by user")

type RetryAfter struct{ Delay time.Duration }

func (e *RetryAfter) Error() string { return "retry after " + e.Delay.String() }

func (b Bot) Deliver(intake, work context.Context, m Messenger, progress func()) error {
	for intake.Err() == nil {
		d, err := b.Outbox.ClaimDelivery(intake, m.Service(), 30*time.Second)
		if err != nil {
			return err
		}
		progress()
		if d == nil {
			select {
			case <-intake.Done():
				return nil
			case <-time.After(250 * time.Millisecond):
				continue
			}
		}
		ctx, cancel := context.WithTimeout(work, 12*time.Second)
		err = m.Send(ctx, d.Recipient, d.Message)
		cancel()
		var limit *RetryAfter
		switch {
		case err == nil:
			err = b.Outbox.MarkSent(work, *d)
		case errors.Is(err, ErrBlocked):
			err = b.Outbox.DeleteBlockedAccount(work, d.AccountID)
		default:
			delay := 5 * time.Second
			if errors.As(err, &limit) {
				delay = max(delay, limit.Delay)
			}
			err = b.Outbox.RetryDelivery(work, *d, time.Now().Add(delay))
		}
		if err != nil {
			return err
		}
	}
	return nil
}
