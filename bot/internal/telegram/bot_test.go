package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/jeremi16/ressist-bot/internal/client"
	"github.com/jeremi16/ressist-bot/internal/config"
)

const token = "123:SECRET"

type call struct{ method, text, markup, chat string }

// world is a fake Telegram plus a fake ressist-api.
type world struct {
	bot     *Bot
	mu      sync.Mutex
	calls   []call
	updates string            // served once
	refuse  map[string]string // Telegram method -> error description
	status  map[string]int    // API path -> status
	replies map[string]string // API path -> body
	posted  []string          // API POST bodies
}

func setup(t *testing.T) *world {
	t.Helper()
	w := &world{refuse: map[string]string{}, status: map[string]int{}, replies: map[string]string{
		"/internal/users/by-telegram/7": `{"id":"u1"}`,
		"/internal/telegram/verify":     `{"success":true,"name":"Ani*"}`,
		"/v1/assignments/complete":      `{}`,
		"/v1/assignments":               `[]`,
	}}
	tg := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		defer w.mu.Unlock()
		method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		switch method {
		case "getMe":
			_, _ = io.WriteString(rw, `{"ok":true,"result":{"id":1,"username":"b"}}`)
			return
		case "getUpdates":
			out := w.updates
			w.updates = ""
			if out == "" {
				out = "[]"
			}
			_, _ = io.WriteString(rw, `{"ok":true,"result":`+out+`}`)
			return
		}
		w.calls = append(w.calls, call{method, r.FormValue("text"), r.FormValue("reply_markup"), r.FormValue("chat_id")})
		if reason, bad := w.refuse[method]; bad {
			_, _ = fmt.Fprintf(rw, `{"ok":false,"error_code":400,"description":%q}`, reason)
			return
		}
		if method == "answerCallbackQuery" {
			_, _ = io.WriteString(rw, `{"ok":true,"result":true}`)
			return
		}
		_, _ = io.WriteString(rw, `{"ok":true,"result":{"message_id":5,"chat":{"id":7}}}`)
	}))
	t.Cleanup(tg.Close)
	api := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		defer w.mu.Unlock()
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			w.posted = append(w.posted, string(body))
		}
		if code := w.status[r.URL.Path]; code != 0 {
			rw.WriteHeader(code)
		}
		_, _ = io.WriteString(rw, w.replies[r.URL.Path])
	}))
	t.Cleanup(api.Close)
	bot, err := newBot(&config.Config{TelegramBotToken: token, TelegramBotUsername: "ressist_bot"}, client.New(api.URL, "t"), tg.URL+"/bot%s/%s")
	if err != nil {
		t.Fatal(err)
	}
	w.bot = bot
	return w
}

func (w *world) tasks(items ...client.Assignment) {
	raw, _ := json.Marshal(items)
	w.replies["/v1/assignments"] = string(raw)
}

func (w *world) take() []call {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.calls
	w.calls = nil
	return out
}

// say sends a command and returns the single reply.
func (w *world) say(t *testing.T, text string) call {
	t.Helper()
	length := len(strings.Fields(text)[0])
	w.bot.handleCommand(&tgbotapi.Message{Text: text, Chat: &tgbotapi.Chat{ID: 7}, From: &tgbotapi.User{UserName: "ani"},
		Entities: []tgbotapi.MessageEntity{{Type: "bot_command", Length: length}}})
	calls := w.take()
	if len(calls) != 1 {
		t.Fatalf("%s produced %d calls: %+v", text, len(calls), calls)
	}
	return calls[0]
}

func (w *world) tap(data, messageText string) []call {
	w.bot.handleCallback(&tgbotapi.CallbackQuery{ID: "q", Data: data,
		Message: &tgbotapi.Message{MessageID: 5, Text: messageText, Chat: &tgbotapi.Chat{ID: 7}}})
	return w.take()
}

func task(id string, in time.Duration) client.Assignment {
	return client.Assignment{ID: id, Title: "T-" + id, Source: "moodle", Status: "pending", Deadline: time.Now().Add(in)}
}

func ptr(s string) *string { return &s }

func TestNewNeedsAToken(t *testing.T) {
	if _, err := New(&config.Config{TelegramBotToken: " "}, nil); err == nil {
		t.Error("expected an error")
	}
}

func TestTokenNeverLeaks(t *testing.T) {
	_, err := newBot(&config.Config{TelegramBotToken: token}, nil, "http://127.0.0.1:1/bot%s/%s")
	if err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("startup error = %v", err)
	}
	w := setup(t)
	w.bot.api.SetAPIEndpoint("http://127.0.0.1:1/bot%s/%s")
	if err := w.bot.Send(7, "x"); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("send error = %v", err)
	}
	if redact(nil, token) != nil {
		t.Error("nil must stay nil")
	}
}

func TestSend(t *testing.T) {
	w := setup(t)
	if err := w.bot.Send(-100, "halo"); err != nil {
		t.Fatal(err)
	}
	if c := w.take(); len(c) != 1 || c[0].text != "halo" || c[0].chat != "-100" {
		t.Errorf("calls = %+v", c)
	}
	w.refuse["sendMessage"] = "Forbidden: bot was blocked"
	if err := w.bot.Send(7, "x"); err == nil {
		t.Error("the scheduler must learn that delivery failed")
	}
}

func TestLooksLikeCode(t *testing.T) {
	for in, want := range map[string]bool{
		"ABCD2345": true, "abcd2345": true, "ABCD12": false, "ABCD23456": false,
		"ABCDO234": false, "ABCD0234": false, "ABCDI234": false, "terima k": false, "": false,
	} {
		if got := looksLikeCode(in); got != want {
			t.Errorf("%q = %v", in, got)
		}
	}
}

func TestStartHandlesUpdatesUntilCancelled(t *testing.T) {
	w := setup(t)
	w.updates = `[{"update_id":1,"message":{"message_id":1,"chat":{"id":7},"text":" abcd2345 "}},
		{"update_id":2,"message":{"message_id":2,"chat":{"id":7},"text":"halo bot"}},
		{"update_id":3},
		{"update_id":4,"message":{"message_id":3,"chat":{"id":7},"text":"/help","entities":[{"type":"bot_command","offset":0,"length":5}]}},
		{"update_id":5,"callback_query":{"id":"q","data":"noop","message":{"message_id":5,"chat":{"id":7}}}}]`
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.bot.Start(ctx) }()
	deadline := time.Now().Add(5 * time.Second)
	var calls []call
	for len(calls) < 3 && time.Now().Before(deadline) {
		calls = append(calls, w.take()...)
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != context.Canceled {
		t.Errorf("err = %v", err)
	}
	if len(calls) != 3 || !strings.Contains(calls[0].text, "berhasil terhubung") || !strings.Contains(calls[1].text, "Daftar Perintah") || calls[2].method != "answerCallbackQuery" {
		t.Errorf("calls = %+v", calls)
	}
	if got := fmt.Sprint(w.posted); got != `[{"chat_id":"7","code":"ABCD2345"}]` {
		t.Errorf("posted = %s", got)
	}
}

func TestVerify(t *testing.T) {
	w := setup(t)
	if c := w.say(t, "/start abcd2345"); !strings.Contains(c.text, `Halo *Ani*\*,`) {
		t.Errorf("reply = %s", c.text)
	}
	if got := w.posted[0]; got != `{"chat_id":"7","code":"ABCD2345","telegram_username":"ani"}` {
		t.Errorf("posted = %s", got)
	}
	for status, want := range map[int]string{404: "tidak valid", 409: "akun Ressist lain", 429: "Terlalu banyak", 500: "Server sedang bermasalah"} {
		w.status["/internal/telegram/verify"] = status
		if c := w.say(t, "/start ABCD2345"); !strings.Contains(c.text, want) {
			t.Errorf("%d = %s", status, c.text)
		}
	}
}

func TestStaticCommands(t *testing.T) {
	w := setup(t)
	if c := w.say(t, "/start"); !strings.Contains(c.text, `@ressist\_bot`) || !strings.Contains(c.text, "ABCD2345") {
		t.Errorf("start = %s", c.text)
	}
	if c := w.say(t, "/help"); !strings.Contains(c.text, "/selesai") {
		t.Errorf("help = %s", c.text)
	}
	if c := w.say(t, "/apa"); !strings.Contains(c.text, "tidak mengerti") {
		t.Errorf("unknown = %s", c.text)
	}
}
