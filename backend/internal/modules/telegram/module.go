package telegram

import (
	"errors"

	"github.com/jeremi16/ressist-api/internal/config"
	"gorm.io/gorm"
)

// Module aggregates telegram layer components. It only sends: reminders and
// the daily briefing are scheduled by the standalone ressist-bot service.
type Module struct {
	Bot     *Bot
	Handler *Handler
}

// New creates a new telegram Module. Without a token Bot is nil and the
// handler answers 503.
func New(cfg *config.Config, db *gorm.DB) (*Module, error) {
	bot, err := NewBot(cfg)
	if err != nil && !errors.Is(err, errTokenMissing) {
		return nil, err
	}
	return &Module{Bot: bot, Handler: NewHandler(db, bot)}, nil
}
