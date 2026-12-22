package scheduler

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/jeremi16/ressist-bot/internal/client"
	"github.com/jeremi16/ressist-bot/internal/markdown"
	"github.com/robfig/cron/v3"
)

var wib = time.FixedZone("WIB", 7*3600)

const detailLink = "[ressist.web.id](https://ressist.web.id)"

// Scheduler sends periodic notifications via the SendFunc (telegram).
// All data comes from ressist-api over HTTP. No DB here.
type Scheduler struct {
	client *client.Client
	send   func(chatID int64, text string) error
	cron   *cron.Cron
}

func New(c *client.Client, send func(chatID int64, text string) error) *Scheduler {
	return &Scheduler{
		client: c,
		send:   send,
		// Skip a tick while the previous one is still sending: two overlapping
		// runs would both see a reminder as unsent and deliver it twice.
		cron: cron.New(cron.WithLocation(wib), cron.WithChain(cron.SkipIfStillRunning(cron.DefaultLogger))),
	}
}

// Start registers cron jobs and blocks until ctx cancelled.
//
// Reminder design (fix untuk "24/12/6/1 tidak bekerja"):
// Satu job tiap 10 menit mengecek SEMUA bucket (24,12,6,3,1) dengan
// window ±12 menit di sisi backend. Desain lama (satu cron sehari per
// bucket, mis. 24h hanya jam 09:00) membuat deadline di jam lain
// tidak pernah kena window ±30 menit.
func (s *Scheduler) Start(ctx context.Context) error {
	jobs := []struct {
		spec string
		fn   func()
		name string
	}{
		{"0 7 * * *", s.sendMorningBriefing, "morning briefing"},
		{"*/10 * * * *", s.sendAllReminders, "all reminders (24/12/6/3/1h)"},
	}
	for _, j := range jobs {
		if _, err := s.cron.AddFunc(j.spec, func() {
			log.Printf("Running %s job...", j.name)
			j.fn()
		}); err != nil {
			return fmt.Errorf("failed to add %s job: %w", j.name, err)
		}
	}

	s.cron.Start()
	log.Println("Bot scheduler started successfully")

	<-ctx.Done()
	s.cron.Stop()
	log.Println("Bot scheduler stopped")
	return nil
}

func (s *Scheduler) sendMorningBriefing() {
	candidates, err := s.client.GetBriefingCandidates()
	if err != nil {
		log.Printf("briefing candidates failed: %v", err)
		return
	}
	log.Printf("morning briefing: %d candidates", len(candidates))
	for _, u := range candidates {
		chatID, ok := parseChatID(u.TelegramChat)
		if !ok {
			log.Printf("morning briefing: user %s has no usable chat id", u.ID)
			continue
		}
		// Already filtered by the API (muted/class/keyword).
		items, err := s.client.GetAssignments(u.ID)
		if err != nil {
			log.Printf("assignments for %s failed: %v", u.ID, err)
			continue
		}
		now := time.Now()
		if err := s.send(chatID, buildBriefing(u.Name, dueForBriefing(items, now), now)); err != nil {
			log.Printf("briefing to %s failed: %v", u.ID, err)
		}
	}
}

// dueForBriefing keeps open tasks due until the end of tomorrow (WIB).
func dueForBriefing(items []client.Assignment, now time.Time) []client.Assignment {
	local := now.In(wib)
	end := time.Date(local.Year(), local.Month(), local.Day()+1, 23, 59, 59, 0, wib)
	var out []client.Assignment
	for _, a := range items {
		if a.Open() && !a.Deadline.Before(now.Add(-time.Hour)) && !a.Deadline.After(end) {
			out = append(out, a)
		}
	}
	return out
}

// sendAllReminders dipanggil tiap 10 menit dan mengecek semua bucket.
// Window 12 menit (interval 10 + buffer 2) agar tidak ada deadline yang
// lolos di sela jadwal, dan MarkReminderSent mencegah duplikat.
func (s *Scheduler) sendAllReminders() {
	for _, h := range []int{24, 12, 6, 3, 1} {
		s.sendReminders(h)
	}
}

func (s *Scheduler) sendReminders(hoursBefore int) {
	key := fmt.Sprintf("%dh", hoursBefore)
	// The API applies the owner's muted, class and keyword filters.
	rows, err := s.client.GetDueAssignments(hoursBefore, 12)
	if err != nil {
		log.Printf("due assignments (%s) failed: %v", key, err)
		return
	}
	sent := 0
	for _, a := range rows {
		if a.Completed || containsReminder(a.RemindersSent, key) || !isReminderHourSelected(a.ReminderHours, hoursBefore) {
			continue
		}
		chatID, ok := parseChatID(a.ChatID)
		if !ok {
			log.Printf("reminder %s: user %s has no usable chat id", key, a.UserID)
			continue
		}
		course := "N/A"
		if a.Course != nil && *a.Course != "" {
			course = *a.Course
		}
		if err := s.send(chatID, buildReminder(a.Title, course, a.Deadline, time.Now())); err != nil {
			log.Printf("reminder to %s failed: %v", a.UserID, err)
			continue
		}
		if err := s.client.MarkReminderSent(a.ID, key); err != nil {
			log.Printf("mark-sent %s failed: %v", a.ID, err)
			continue
		}
		sent++
	}
	if len(rows) > 0 {
		log.Printf("reminders (%s): %d due, %d sent", key, len(rows), sent)
	}
}

func parseChatID(raw *string) (int64, bool) {
	if raw == nil {
		return 0, false
	}
	id, err := strconv.ParseInt(strings.TrimSpace(*raw), 10, 64)
	return id, err == nil
}

func containsReminder(reminders, key string) bool {
	for _, p := range strings.Split(reminders, ",") {
		if strings.TrimSpace(p) == key {
			return true
		}
	}
	return false
}

// isReminderHourSelected reads a list like "[24,6]" or `["24","6"]`. Blank
// means the default; "[]" means the user wants no reminders.
func isReminderHourSelected(raw string, hoursBefore int) bool {
	if strings.TrimSpace(raw) == "" {
		raw = "[24,12,6,1]"
	}
	target := strconv.Itoa(hoursBefore)
	for _, part := range strings.Split(raw, ",") {
		if strings.Trim(part, "[]\" \t\n") == target {
			return true
		}
	}
	return false
}

func buildBriefing(name string, items []client.Assignment, now time.Time) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "☀️ %s\n\n", markdown.Bold("Selamat Pagi, "+name+"!"))
	fmt.Fprintf(&sb, "📅 %s\n\n", now.In(wib).Format("Monday, 2 January 2006"))
	sb.WriteString("📚 *Tugas yang Belum Dikerjakan:*\n\n")
	if len(items) == 0 {
		sb.WriteString("Yeay! Semua tugas sudah selesai. Santai dulu yuk! ☕\n\n")
	}
	units := markdown.Units(sb.String())
	for i, a := range items {
		course := "N/A"
		if a.Course != nil && *a.Course != "" {
			course = *a.Course
		}
		item := fmt.Sprintf("%d. %s\n   📖 %s\n   ⏰ %s\n\n",
			i+1, markdown.Bold(a.Title), markdown.Escape(course), a.Deadline.In(wib).Format("Monday, 2 Jan 15:04"))
		// An oversized message is rejected whole, so stop early and say so.
		if units += markdown.Units(item); units > markdown.MaxUnits {
			fmt.Fprintf(&sb, "_…dan %d tugas lainnya._\n\n", len(items)-i)
			break
		}
		sb.WriteString(item)
	}
	sb.WriteString("Semangat belajarnya! 💪\n\n🌐 *Cek detail di:* " + detailLink)
	return sb.String()
}

func buildReminder(title, course string, due, now time.Time) string {
	hours := max(0, int(due.Sub(now).Hours()))
	emoji := "📌"
	switch {
	case hours <= 3:
		emoji = "🚨"
	case hours <= 12:
		emoji = "⚠️"
	}
	return fmt.Sprintf(
		"%s *Pengingat Tugas*\n\n📚 *Kelas:* %s\n📝 *Tugas:* %s\n⏰ *Deadline:* %s\n⏳ *Sisa Waktu:* %s\n\nAyo segera dikerjakan! 💪\n\n🌐 *Detail:* "+detailLink,
		emoji, markdown.Escape(course), markdown.Escape(title), due.In(wib).Format("Monday, 2 Jan 2006 15:04 WIB"), reminderDayLabel(due, now),
	)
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
