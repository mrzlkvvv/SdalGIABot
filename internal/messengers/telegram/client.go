package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/mrzlkvvv/SdalGIABot/internal/app"
)

type Client struct {
	API        *tgbot.Bot
	AdminIDs   map[int64]struct{}
	httpClient *http.Client
	endpoint   string
	OnProgress func()
}

var _ app.Messenger = (*Client)(nil)

func New(token, proxy string) (*Client, error) {
	if token == "" {
		return nil, errors.New("TELEGRAM_BOT_TOKEN is required")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if proxy == "" {
		proxy = "socks5h://xray:10808"
	}
	u, err := url.Parse(proxy)
	if err != nil || u.Hostname() == "" || u.Port() == "" || (u.Scheme != "socks5h" && u.Scheme != "socks5") {
		return nil, errors.New("invalid SOCKS5 PROXY_URL")
	}
	transport.Proxy = http.ProxyURL(u)
	client := &http.Client{Transport: transport, Timeout: 20 * time.Second}
	api, err := tgbot.New(token, tgbot.WithHTTPClient(10*time.Second, client), tgbot.WithSkipGetMe())
	if err != nil {
		return nil, err
	}
	return &Client{API: api, httpClient: client, endpoint: "https://api.telegram.org/bot" + token + "/getUpdates"}, nil
}

func (*Client) Service() string { return "telegram" }

// Запрашиваем следующую порцию только после фиксации всех предыдущих событий.
func (c *Client) Receive(ctx context.Context, inbox app.Inbox) error {
	var offset int64
	for ctx.Err() == nil {
		updates, delay, err := c.poll(ctx, offset)
		if err != nil {
			return err
		}
		if delay > 0 {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(delay):
				continue
			}
		}
		if c.OnProgress != nil {
			c.OnProgress()
		}
		for _, update := range updates {
			if ctx.Err() != nil {
				return nil
			}
			if event, ok := decode(update); ok {
				log := slog.With("user_id", event.Sender.ExternalID, "update_id", event.ID, "action", event.Action.Name)
				if q := update.CallbackQuery; q != nil {
					log.Info("telegram callback", "data", q.Data, "message_id", event.MessageID)
				} else {
					log.Info("telegram incoming", "message", update.Message)
				}
				if err := inbox.ApplyOnce(ctx, event); err != nil {
					log.Error("telegram processing", "outcome", "failed")
					return err
				}
				log.Info("telegram processing", "outcome", "committed")
			}
			offset = update.ID + 1
			if q := update.CallbackQuery; q != nil {
				ack, cancel := context.WithTimeout(ctx, 2*time.Second)
				_, _ = c.API.AnswerCallbackQuery(ack, &tgbot.AnswerCallbackQueryParams{CallbackQueryID: q.ID})
				cancel()
			}
		}
	}
	return nil
}

func (c *Client) poll(ctx context.Context, offset int64) ([]models.Update, time.Duration, error) {
	params := url.Values{"offset": {strconv.FormatInt(offset, 10)}, "timeout": {"10"}, "allowed_updates": {`["message","callback_query"]`}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return nil, 0, errors.New("invalid Telegram endpoint")
	}
	response, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 2 * time.Second, nil
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == 401 || response.StatusCode == 404 || response.StatusCode == 409 {
		return nil, 0, errors.New("Telegram getUpdates: " + response.Status)
	}
	var batch struct {
		OK         bool
		Result     []models.Update
		Parameters struct {
			Retry int `json:"retry_after"`
		}
	}
	if err := json.NewDecoder(response.Body).Decode(&batch); err != nil || !batch.OK {
		return nil, time.Duration(max(2, batch.Parameters.Retry)) * time.Second, nil
	}
	return batch.Result, 0, nil
}

func decode(u models.Update) (app.Event, bool) {
	e := app.Event{ID: strconv.FormatInt(u.ID, 10)}
	m := u.Message
	if q := u.CallbackQuery; q != nil {
		m = q.Message.Message
		if m == nil || q.From.ID != m.Chat.ID {
			return e, false
		}
		parts := strings.Split(q.Data, "|")
		if len(parts) != 3 {
			return e, false
		}
		switch parts[0] {
		case app.Statistics, app.RequestCleanup, app.ConfirmCleanup, app.CancelCleanup,
			app.RequestDeletion, app.ConfirmDeletion, app.CancelDeletion,
			"profile", "profile_fields", "fields_back", "field", "field_back", "change", "clear", "set_region",
			"transfer", "cancel_transfer", "grade", "region", "skip", "toggle", "home", "years", "year", "next", "prev", app.ConfirmSubjects, app.EditSubjects, app.SaveSubjects, app.CancelSubjects, app.OpenResults:
			e.Action = app.Action{Name: parts[0], Value: parts[1], MenuID: parts[2]}
		default:
			return e, false
		}
		e.MessageID = m.ID
	} else if m != nil {
		e.Action = app.Action{Name: "text", Value: m.Text}
		switch m.Text {
		case statsButton:
			e.Action = app.Action{Name: app.Statistics}
		case resultsButton:
			e.Action = app.Action{Name: "years"}
		case subjectsButton:
			e.Action = app.Action{Name: "subjects"}
		case profileButton:
			e.Action = app.Action{Name: "profile"}
		case "/start":
			// Системное событие кнопки «Начать» в Telegram.
			e.Action = app.Action{Name: "start"}
		}
	}
	if m == nil || m.Chat.Type != models.ChatTypePrivate {
		return e, false
	}
	e.Sender = app.Address{Service: "telegram", ExternalID: m.Chat.ID}
	return e, true
}

func (c *Client) Send(ctx context.Context, recipient app.Address, message app.Message) (sendErr error) {
	_, admin := c.AdminIDs[recipient.ExternalID]
	if !admin {
		for _, a := range message.Actions {
			if a.IsAdmin() {
				return nil
			}
		}
	}
	text, markup := renderFor(message, admin)
	defer func() {
		// Ошибка транспорта может содержать URL с токеном бота.
		status := "sent"
		var limit *app.RetryAfter
		switch {
		case errors.Is(sendErr, app.ErrBlocked):
			status = "blocked"
		case errors.As(sendErr, &limit):
			status = "rate_limited"
		case sendErr != nil:
			status = "failed"
		}
		slog.Info("telegram outgoing", "user_id", recipient.ExternalID, "text", text, "markup", markup, "edit_id", message.EditID, "outcome", status)
	}()
	if message.EditID != 0 {
		_, err := c.API.EditMessageText(ctx, &tgbot.EditMessageTextParams{ChatID: recipient.ExternalID, MessageID: message.EditID, Text: text, ReplyMarkup: markup})
		if err == nil || strings.Contains(err.Error(), "message is not modified") {
			return nil
		}
		if !strings.Contains(err.Error(), "message to edit not found") && !strings.Contains(err.Error(), "message can't be edited") {
			return classify(err)
		}
	}
	_, err := c.API.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: recipient.ExternalID, Text: text, ReplyMarkup: markup})
	return classify(err)
}

func classify(err error) error {
	if errors.Is(err, tgbot.ErrorForbidden) && strings.Contains(err.Error(), "bot was blocked by the user") {
		return app.ErrBlocked
	}
	var limit *tgbot.TooManyRequestsError
	if errors.As(err, &limit) {
		return &app.RetryAfter{Delay: time.Duration(limit.RetryAfter) * time.Second}
	}
	return err
}
