package app

import (
	"context"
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
	ID     string
	Sender Address
	Action Action
}

// Message описывает ответ пользователю. Адаптер выбирает клавиатуру и формат доставки.
type Message struct {
	Text     string
	Actions  []Action
	Subjects []string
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
