package telegram

import (
	"context"
	"errors"

	tgbot "github.com/go-telegram/bot"
	"github.com/mrzlkvvv/SdalGIABot/internal/app"
)

// Client adapts private updates to Inbox and renders app.Message for delivery.
type Client struct {
	API      *tgbot.Bot
	AdminIDs map[int64]struct{}
}

var _ app.Messenger = (*Client)(nil)

func (*Client) Service() string { return "telegram" }

func (c *Client) Receive(ctx context.Context, inbox app.Inbox) error {
	// TODO: poll private updates and commit each to inbox before advancing the offset.
	return errors.New("telegram: polling not implemented")
}

func (c *Client) Send(ctx context.Context, recipient app.Address, message app.Message) error {
	// TODO: render message for the recipient and classify Telegram errors.
	return errors.New("telegram: delivery not implemented")
}
