package config

import "testing"

func TestLoad(t *testing.T) {
	t.Chdir(t.TempDir()) // no .env here
	for _, key := range []string{"ENV", "BOT_PORT", "API_BASE_URL", "BOT_SERVICE_TOKEN", "TELEGRAM_BOT_TOKEN", "TELEGRAM_BOT_USERNAME", "BOT_POLL_TIMEOUT"} {
		t.Setenv(key, "")
	}
	if got, want := *Load(), (Config{Env: "development", BotPort: "8081", APIBaseURL: "http://localhost:8080", TelegramBotUsername: "ressist_bot", PollTimeout: 60}); got != want {
		t.Errorf("defaults = %+v", got)
	}
	t.Setenv("API_BASE_URL", " https://api.test/ ")
	t.Setenv("BOT_SERVICE_TOKEN", " tok ")
	t.Setenv("BOT_POLL_TIMEOUT", "30")
	if got := Load(); got.APIBaseURL != "https://api.test" || got.BotServiceToken != "tok" || got.PollTimeout != 30 {
		t.Errorf("cfg = %+v", got)
	}
	t.Setenv("BOT_POLL_TIMEOUT", "soon")
	if got := Load().PollTimeout; got != 60 {
		t.Errorf("invalid timeout = %d", got)
	}
}
