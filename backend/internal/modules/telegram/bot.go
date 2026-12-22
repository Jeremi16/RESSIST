package telegram

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/jeremi16/ressist-api/internal/config"
)

// telegramHTTPTimeout bounds every Bot API call. tgbotapi sends without a
// context, so the client timeout is the only thing that can end a hung call.
const telegramHTTPTimeout = 10 * time.Second

var errTokenMissing = errors.New("telegram bot token is missing")

// Bot sends messages through the Telegram Bot API.
//
// It never polls: getUpdates belongs to the standalone ressist-bot service,
// and a second poller makes Telegram answer "Conflict: terminated by other
// getUpdates request". Codes are redeemed at POST /internal/telegram/verify.
type Bot struct {
	api *tgbotapi.BotAPI
}

// NewBot creates a sender. It makes no network call: tgbotapi.NewBotAPI calls
// getMe, and one failed call at startup disabled Telegram until a restart.
func NewBot(cfg *config.Config) (*Bot, error) {
	return newBot(cfg, tgbotapi.APIEndpoint)
}

func newBot(cfg *config.Config, endpoint string) (*Bot, error) {
	if cfg.TelegramBotToken == "" {
		return nil, errTokenMissing
	}
	api := &tgbotapi.BotAPI{
		Token:  cfg.TelegramBotToken,
		Client: &http.Client{Timeout: telegramHTTPTimeout},
		Buffer: 100,
	}
	api.SetAPIEndpoint(endpoint)
	return &Bot{api: api}, nil
}

// SendMessage sends a markdown message to a chat.
func (b *Bot) SendMessage(chatID int64, message string) error {
	msg := tgbotapi.NewMessage(chatID, message)
	msg.ParseMode = tgbotapi.ModeMarkdown
	_, err := b.api.Send(msg)
	// A *url.Error prints the request URL, which contains the bot token, and
	// callers put this error in HTTP responses.
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return fmt.Errorf("telegram request failed: %w", urlErr.Err)
	}
	return err
}
