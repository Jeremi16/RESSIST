# telegram — Sender-only (Test Endpoints)

> Lokasi: `internal/modules/telegram/` | DI: `internal/app/container.go:57` | Router: `shared/router/router.go:132`

Tanggung jawab di proses API: **hanya kirim** test reminder/briefing via Bot API (aman dari N replica). **Tidak polling** — polling lives in standalone `bot/` (replicas=1) untuk hindari `Conflict: terminated by other getUpdates`.

## Struktur File

| File | Peran | Status |
|------|-------|--------|
| `module.go` | `type Module{*Handler, Bot *Bot}` + `New(cfg,db)` — nil Bot jika `TELEGRAM_BOT_TOKEN=""` | Aktif |
| `service.go` | `buildReminderMessage`, `buildMorningBriefingMessage`, label sisa waktu | Aktif |
| `markdown.go` | Escape Markdown legacy Telegram dan batas panjang pesan | Aktif |
| `handler.go` | `SendTestReminder`, `SendMorningBriefing` | Aktif |
| `bot.go` | `Bot.SendMessage`; token bot disensor dari pesan error | Aktif |

## Routes — `AccessToken` (JWT, via BFF)

| Method | Path | Handler | Deskripsi |
|--------|------|---------|-----------|
| `POST` | `/v1/telegram/test-reminder` | `SendTestReminder` | Jika `bot==nil` → 503. Load nearest `Event deadline>now ORDER deadline ASC` else dummy, `SendAssignmentNotification`. Butuh user `telegram_enabled && chat_id`. |
| `POST` | `/v1/telegram/test-briefing` | `SendMorningBriefing` | Require `telegram_enabled && chat_id`, `deadline BETWEEN now AND endOfNextDay` filter via `classcode.Filter`, build markdown briefing, `SendMessage`. |

Dipanggil dari dashboard via BFF `POST /api/telegram/test-reminder` → `POST /v1/telegram/test-reminder` (`frontend/server/app.ts`).

## Env

`TELEGRAM_BOT_TOKEN` (kosong → `Bot==nil` → test endpoints 503), `TELEGRAM_BOT_USERNAME=ressist_bot`.

## Contoh

```bash
curl -X POST -H "Authorization: Bearer <jwt>" http://localhost:8080/v1/telegram/test-reminder
curl -X POST -H "Authorization: Bearer <jwt>" http://localhost:8080/v1/telegram/test-briefing
```
