package telegram

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/mrzlkvvv/SdalGIABot/internal/app"
)

type testInbox struct{ events []app.Event }

func (i *testInbox) ApplyOnce(_ context.Context, e app.Event) error {
	i.events = append(i.events, e)
	if e.ID == "12" {
		return errors.New("commit failed")
	}
	return nil
}

func TestPollCommitAndEdit(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(previous)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/getUpdates":
			switch r.URL.Query().Get("offset") {
			case "0":
				_, _ = fmt.Fprint(w, `{"ok":true,"result":[{"update_id":9,"message":{"chat":{"type":"group","id":-1},"text":"/start"}},{"update_id":10,"message":{"chat":{"type":"private","id":42},"text":"/start"}},{"update_id":11,"message":{"chat":{"type":"private","id":42},"caption":"Подпись","document":{"file_id":"attachment","file_name":"report.pdf"}}}]}`)
			case "12":
				_, _ = fmt.Fprint(w, `{"ok":true,"result":[{"update_id":12,"callback_query":{"from":{"id":42},"message":{"date":1,"message_id":88,"chat":{"type":"private","id":42}},"data":"toggle|math|menu"}}]}`)
			default:
				t.Errorf("offset %v", r.URL)
				w.WriteHeader(409)
			}
		case "/bot123:test/editMessageText":
			if r.FormValue("message_id") != "88" || r.FormValue("reply_markup") == "" {
				t.Error("missing edit parameters")
			}
			_, _ = fmt.Fprint(w, `{"ok":true,"result":{"message_id":88}}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer server.Close()
	api, err := tgbot.New("123:test", tgbot.WithServerURL(server.URL), tgbot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	c := Client{API: api, httpClient: server.Client(), endpoint: server.URL + "/getUpdates"}
	inbox := &testInbox{}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	err = c.Receive(ctx, inbox)
	if err == nil || err.Error() != "commit failed" || len(inbox.events) != 3 || inbox.events[0].Action.Name != "start" {
		t.Fatalf("%v %v", inbox.events, err)
	}
	e := inbox.events[2]
	if e.MessageID != 88 || e.Action.Value != "math" || e.Action.MenuID != "menu" {
		t.Fatal(e)
	}
	if err := c.Send(ctx, e.Sender, app.Message{EditID: e.MessageID, Text: "Выберите предметы", Subjects: []string{"math"}, Actions: []app.Action{e.Action}}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"user_id":42`, `"text":"/start"`, `"caption":"Подпись"`, `"file_name":"report.pdf"`, `"action":"toggle"`, `"outcome":"committed"`, `"outcome":"failed"`, `"outcome":"sent"`, `Выберите предметы\n\nВыбрано · Математика`} {
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("missing %s in %s", want, logs.String())
		}
	}
	if strings.Contains(logs.String(), "123:test") || strings.Contains(logs.String(), `"user_id":-1`) {
		t.Fatal(logs.String())
	}
}

func TestTelegramUsesSOCKS5(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	client, err := New("123:test", "socks5h://"+listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	targets := make(chan string, 2)
	go func() {
		defer close(targets)
		for range 2 {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			target := readSOCKSTarget(conn)
			_ = conn.Close()
			targets <- target
		}
	}()
	_, _, _ = client.poll(ctx, 0)
	_ = client.Send(ctx, app.Address{ExternalID: 42}, app.Message{Text: "Проверка"})
	for range 2 {
		select {
		case target := <-targets:
			if target != "api.telegram.org:443" {
				t.Fatalf("SOCKS target %q", target)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func readSOCKSTarget(conn net.Conn) string {
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	var greeting [3]byte
	if _, err := io.ReadFull(conn, greeting[:]); err != nil || greeting != [3]byte{5, 1, 0} {
		return ""
	}
	if _, err := conn.Write([]byte{5, 0}); err != nil {
		return ""
	}
	var header [5]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil || header[3] != 3 {
		return ""
	}
	size := int(header[4])
	data := make([]byte, size+2)
	if _, err := io.ReadFull(conn, data); err != nil {
		return ""
	}
	return fmt.Sprintf("%s:%d", data[:size], int(data[size])*256+int(data[size+1]))
}

func TestMainKeyboard(t *testing.T) {
	_, markup := renderFor(app.Message{MainMenu: true}, false)
	keyboard, ok := markup.(*models.ReplyKeyboardMarkup)
	if !ok || !keyboard.IsPersistent || len(keyboard.Keyboard) != 1 || len(keyboard.Keyboard[0]) != 3 {
		t.Fatal(markup)
	}
	for i, name := range []string{"years", "subjects", "profile"} {
		button := keyboard.Keyboard[0][i]
		if i == 0 && button.Text != "📚 Результаты" {
			t.Fatal(button.Text)
		}
		e, ok := decode(models.Update{Message: &models.Message{Chat: models.Chat{ID: 1, Type: models.ChatTypePrivate}, Text: button.Text}})
		if !ok || e.Action.Name != name {
			t.Fatal(e)
		}
	}
}

func TestDeletionKeyboard(t *testing.T) {
	_, markup := renderFor(app.Message{RemoveKeyboard: true}, false)
	if remove, ok := markup.(*models.ReplyKeyboardRemove); !ok || !remove.RemoveKeyboard {
		t.Fatal(markup)
	}
}

func TestEditButtons(t *testing.T) {
	for _, tc := range []struct{ name, value, label string }{
		{app.RequestDeletion, "", "Удалить аккаунт"}, {app.ConfirmDeletion, "", "Удалить"}, {app.CancelDeletion, "", "Отмена"},
		{app.EditSubjects, "", "Изменить предметы"}, {app.SaveSubjects, "", "Сохранить"}, {app.CancelSubjects, "", "Отмена"},
		{"profile_fields", "", "Изменить данные"}, {"field", "registration_code", "Код регистрации"},
		{"field", "passport", "Номер паспорта"}, {"change", "registration_code", "Изменить"},
		{"clear", "passport", "Очистить"}, {"set_region", "other", "Другой регион"},
		{"profile", "", "Назад"}, {"fields_back", "", "Назад"}, {"field_back", "region", "Назад"},
	} {
		action := app.Action{Name: tc.name, Value: tc.value, MenuID: "01234567-89ab-cdef-0123-456789abcdef"}
		_, markup := renderFor(app.Message{Actions: []app.Action{action}}, false)
		keyboard, ok := markup.(*models.InlineKeyboardMarkup)
		if !ok || len(keyboard.InlineKeyboard) != 1 {
			t.Fatal(markup)
		}
		button := keyboard.InlineKeyboard[0][0]
		if button.Text != tc.label || len(button.CallbackData) > 64 {
			t.Fatal(button)
		}
		q := &models.CallbackQuery{Data: button.CallbackData}
		q.From.ID = 42
		q.Message.Message = &models.Message{Chat: models.Chat{ID: 42, Type: models.ChatTypePrivate}}
		e, ok := decode(models.Update{CallbackQuery: q})
		if !ok || e.Action != action {
			t.Fatal(e)
		}
	}
}

func TestAdminKeyboardAndCallbacks(t *testing.T) {
	_, markup := renderFor(app.Message{MainMenu: true}, true)
	keyboard := markup.(*models.ReplyKeyboardMarkup).Keyboard
	if len(keyboard) != 2 || keyboard[1][0].Text != statsButton {
		t.Fatal(keyboard)
	}
	m := &models.Message{Chat: models.Chat{ID: 5, Type: models.ChatTypePrivate}, Text: statsButton}
	if e, ok := decode(models.Update{Message: m}); !ok || e.Action.Name != app.Statistics {
		t.Fatal(e)
	}
	for _, admin := range []bool{false, true} {
		_, start := renderFor(app.Message{Actions: []app.Action{{Name: "grade", Value: "9"}}}, admin)
		rows := start.(*models.InlineKeyboardMarkup).InlineKeyboard
		if (rows[len(rows)-1][0].Text == statsButton) != admin {
			t.Fatal(rows)
		}
	}
	for _, a := range []app.Action{
		{Name: app.Statistics, Value: "2025", MenuID: "prev"},
		{Name: app.RequestCleanup, Value: "2025", MenuID: "12"},
		{Name: app.ConfirmCleanup, Value: "2025", MenuID: "01234567-89ab-cdef-0123-456789abcdef"},
		{Name: app.CancelCleanup, Value: "2025", MenuID: "01234567-89ab-cdef-0123-456789abcdef"},
	} {
		msg := app.Message{Actions: []app.Action{a}}
		_, buttons := renderFor(msg, true)
		b := buttons.(*models.InlineKeyboardMarkup).InlineKeyboard[0][0]
		if len(b.CallbackData) > 64 || b.Text == "" {
			t.Fatal(b)
		}
		q := &models.CallbackQuery{Data: b.CallbackData}
		q.From.ID = 5
		q.Message.Message = m
		update := models.Update{CallbackQuery: q}
		if e, ok := decode(update); !ok || e.Action != a {
			t.Fatal(e)
		}
		q.From.ID = 6
		if _, ok := decode(update); ok {
			t.Fatal("foreign callback accepted")
		}
		q.From.ID = 5
		m.Chat.Type = models.ChatTypeGroup
		if _, ok := decode(update); ok {
			t.Fatal("group callback accepted")
		}
		m.Chat.Type = models.ChatTypePrivate
		// У сообщения уже есть запись в очереди, но получатель больше не администратор.
		if err := (&Client{}).Send(t.Context(), app.Address{Service: "telegram", ExternalID: 5}, msg); err != nil {
			t.Fatal(err)
		}
	}
}
