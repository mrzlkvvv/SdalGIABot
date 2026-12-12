package app

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
)

const (
	RequestDeletion = "delete_account"
	ConfirmDeletion = "confirm_delete"
	CancelDeletion  = "cancel_delete"
)

func (c Conversation) handleDeletion(ctx context.Context, event Event) error {
	deleted := false
	err := c.Store.OnceExisting(ctx, event.Sender, event.ID, func(tx EventTx) error {
		s, err := tx.Registration()
		if err != nil {
			return err
		}
		a := event.Action
		if a.Name == RequestDeletion {
			token, err := tx.SetDeletionPending(true)
			if err != nil {
				return err
			}
			return tx.Reply(Message{
				Text:    "Удалить аккаунт? Все данные профиля, подписки и история результатов будут удалены без возможности восстановления.",
				Actions: []Action{{Name: ConfirmDeletion, MenuID: token}, {Name: CancelDeletion, MenuID: token}},
			})
		}
		if a.MenuID == "" || a.MenuID != s.DeletionToken {
			return tx.Reply(Message{Text: "Это подтверждение уже недействительно."})
		}
		if a.Name == ConfirmDeletion {
			if c.Send == nil {
				return errors.New("missing deletion confirmation sender")
			}
			if err := tx.DeleteAccount(); err != nil {
				return err
			}
			deleted = true
			return nil
		}
		if _, err := tx.SetDeletionPending(false); err != nil {
			return err
		}
		switch {
		case s.Step == "complete":
			return tx.Reply(profileMessage(s))
		case strings.HasPrefix(s.Step, "edit_"):
			return tx.Reply(editPrompt(s, strings.TrimPrefix(s.Step, "edit_")))
		default:
			return tx.Reply(prompt(s))
		}
	})
	if err != nil || !deleted {
		return err
	}
	// Очередь сообщений удалена вместе с аккаунтом. Повторять входящее событие уже нельзя.
	sendCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if err := c.Send(sendCtx, event.Sender, Message{Text: "Аккаунт удалён. Все данные профиля, подписки и история результатов удалены.", RemoveKeyboard: true}); err != nil {
		slog.Warn("failed to deliver account deletion confirmation", "service", event.Sender.Service)
	}
	return nil
}
