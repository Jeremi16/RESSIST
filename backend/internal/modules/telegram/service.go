package telegram

import (
	"fmt"
	"strings"
	"time"

	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/pkg/coursealias"
	"github.com/jeremi16/ressist-api/internal/pkg/text"
)

var wib = time.FixedZone("WIB", 7*3600)

const detailLink = "[ressist.web.id](https://ressist.web.id)"

// buildReminderMessage renders the reminder for one assignment.
func buildReminderMessage(title, course string, due, now time.Time) string {
	remaining := due.Sub(now)
	hours := max(0, int(remaining.Hours()))
	emoji := "📌"
	switch {
	case hours <= 3:
		emoji = "🚨"
	case hours <= 12:
		emoji = "⚠️"
	}
	return fmt.Sprintf(
		"%s *Pengingat Tugas*\n\n"+
			"📚 *Kelas:* %s\n"+
			"📝 *Tugas:* %s\n"+
			"⏰ *Deadline:* %s\n"+
			"⏳ *Sisa Waktu:* %s\n\n"+
			"Ayo segera dikerjakan! 💪\n\n"+
			"🌐 *Detail:* "+detailLink,
		emoji,
		escapeMarkdown(truncate(course, maxFieldRunes)),
		escapeMarkdown(truncate(title, maxFieldRunes)),
		due.In(wib).Format("Monday, 2 Jan 2006 15:04 WIB"),
		reminderDayLabel(due, now),
	)
}

// buildMorningBriefingMessage renders the briefing. It stops adding tasks
// before Telegram's length limit, because an oversized message is rejected
// whole. more says the caller already dropped some tasks.
func buildMorningBriefingMessage(userName string, assignments []models.Event, aliases map[string]string, more bool, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "☀️ %s\n\n", boldMarkdown("Selamat Pagi, "+truncate(userName, maxFieldRunes)+"!"))
	fmt.Fprintf(&b, "📅 %s\n\n", now.In(wib).Format("Monday, 2 January 2006"))
	b.WriteString("📚 *Tugas yang Belum Dikerjakan:*\n\n")

	if len(assignments) == 0 && !more {
		b.WriteString("Yeay! Semua tugas sudah selesai. Santai dulu yuk! ☕\n\n")
	}
	units := messageUnits(b.String())
	for i, a := range assignments {
		course := coursealias.Apply(text.Dereference(a.Course, "N/A"), aliases)
		item := fmt.Sprintf("%d. %s\n   📖 %s\n   ⏰ %s\n\n",
			i+1,
			boldMarkdown(truncate(a.Title, maxFieldRunes)),
			escapeMarkdown(truncate(course, maxFieldRunes)),
			a.Deadline.In(wib).Format("Monday, 2 Jan 15:04"),
		)
		units += messageUnits(item)
		if units > maxMessageUnits {
			more = true
			break
		}
		b.WriteString(item)
	}
	if more {
		b.WriteString("_…dan tugas lainnya. Buka dashboard untuk daftar lengkap._\n\n")
	}
	b.WriteString("Semangat belajarnya! 💪\n\n🌐 *Cek detail di:* " + detailLink)
	return b.String()
}

// reminderDayLabel maps reminder countdowns: midnight WIB in the 24-48h
// bucket -> "Hari ini", otherwise "besok" only when diff <=24h and the WIB
// calendar day differs. Outside those cases it falls back to "N jam".
func reminderDayLabel(due, now time.Time) string {
	remaining := due.Sub(now)
	hours := max(0, int(remaining.Hours()))
	dl, nw := due.In(wib), now.In(wib)
	otherDay := dl.YearDay() != nw.YearDay() || dl.Year() != nw.Year()
	isMidnight := dl.Hour() == 0 && dl.Minute() == 0
	switch {
	case hours >= 24 && hours < 48 && isMidnight:
		return "Hari ini"
	case remaining > 0 && remaining <= 24*time.Hour && otherDay && !isMidnight:
		return "besok"
	case hours == 0 && remaining >= time.Minute:
		return fmt.Sprintf("%d menit", int(remaining.Minutes()))
	default:
		return fmt.Sprintf("%d jam", hours)
	}
}
