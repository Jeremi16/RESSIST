package telegram

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/jeremi16/ressist-bot/internal/client"
	"github.com/jeremi16/ressist-bot/internal/markdown"
)

var wib = time.FixedZone("WIB", 7*3600)

func deref(s *string, fallback string) string {
	if s == nil || strings.TrimSpace(*s) == "" {
		return fallback
	}
	return *s
}

const pageSize = 5

func urgencyEmoji(due, now time.Time) string {
	hours := int(due.Sub(now).Hours())
	switch {
	case hours <= 3:
		return "🚨"
	case hours <= 12:
		return "⚠️"
	case hours <= 24:
		return "⏰"
	default:
		return "📌"
	}
}

// webLink returns the task's link, or "" when Telegram would refuse it: one
// bad button URL makes it reject the whole message.
func webLink(a client.Assignment) string {
	link := strings.TrimSpace(deref(a.URL, ""))
	if u, err := url.Parse(link); err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return link
}

func isClassroom(a client.Assignment) bool {
	return strings.Contains(strings.ToLower(a.Source), "google")
}

func timeRemaining(due, now time.Time) string {
	d := due.Sub(now)
	if d < 0 {
		return "terlewat"
	}
	h := int(d.Hours())
	if h == 0 {
		return fmt.Sprintf("%d menit", int(d.Minutes()))
	}
	if h < 24 {
		return fmt.Sprintf("%d jam", h)
	}
	days := h / 24
	rem := h % 24
	if rem == 0 {
		if days == 1 {
			return dayLabelForTomorrow(due, now)
		}
		return fmt.Sprintf("%d hari", days)
	}
	return fmt.Sprintf("%d hari %d jam", days, rem)
}

// dayLabelForTomorrow maps the "1 hari" bucket: midnight WIB -> "Hari ini",
// otherwise "besok" only when diff <=24h and the WIB calendar day differs.
func dayLabelForTomorrow(due, now time.Time) string {
	dl, nw := due.In(wib), now.In(wib)
	if dl.Hour() == 0 && dl.Minute() == 0 {
		return "Hari ini"
	}
	if due.Sub(now) <= 24*time.Hour && (dl.YearDay() != nw.YearDay() || dl.Year() != nw.Year()) {
		return "besok"
	}
	return "1 hari"
}

func pending(a []client.Assignment) []client.Assignment {
	out := make([]client.Assignment, 0, len(a))
	for _, x := range a {
		if x.Open() {
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Deadline.Before(out[j].Deadline) })
	return out
}

func formatAssignmentListPaged(title string, items []client.Assignment, page int, now time.Time) string {
	var sb strings.Builder
	sb.WriteString(title)
	total := len(items)
	if total == 0 {
		sb.WriteString("\n\nYeay! Tidak ada tugas. Santai dulu yuk! ☕\n")
		return sb.String()
	}
	pages := (total + pageSize - 1) / pageSize
	if page < 0 {
		page = 0
	}
	if page >= pages {
		page = pages - 1
	}
	sb.WriteString(fmt.Sprintf(" — hal %d/%d\n\n", page+1, pages))
	start := page * pageSize
	end := start + pageSize
	if end > total {
		end = total
	}
	for i := start; i < end; i++ {
		a := items[i]
		course := deref(a.Course, "N/A")
		dl := a.Deadline.In(wib)
		emoji := urgencyEmoji(a.Deadline, now)
		sb.WriteString(fmt.Sprintf("%s %s\n", emoji, markdown.Bold(fmt.Sprintf("%d. %s", i+1, a.Title))))
		sb.WriteString(fmt.Sprintf("   📖 %s", markdown.Escape(course)))
		if a.ClassCode != nil && strings.TrimSpace(*a.ClassCode) != "" {
			sb.WriteString(fmt.Sprintf(" · %s", markdown.Code(strings.TrimSpace(*a.ClassCode))))
		}
		sb.WriteString("\n")
		sb.WriteString(fmt.Sprintf("   ⏰ %s (%s)\n", dl.Format("Monday, 2 Jan 15:04"), timeRemaining(a.Deadline, now)))
		if isClassroom(a) {
			sb.WriteString("   🔒 Classroom (ikuti Classroom)\n")
		} else {
			sb.WriteString(fmt.Sprintf("   🆔 `%s`\n", a.ID))
		}
		// The link is on the "Buka" button; printing it here as well could push
		// a page of long URLs over the message limit.
		sb.WriteString("\n")
	}
	if total > pageSize {
		sb.WriteString(fmt.Sprintf("_%d tugas total, %d di halaman ini_\n", total, end-start))
	}
	sb.WriteString("Tap tombol di bawah untuk aksi cepat.\n")
	sb.WriteString("🌐 Detail: [ressist.web.id](https://ressist.web.id)")
	return sb.String()
}

func formatDetail(a client.Assignment, now time.Time) string {
	var sb strings.Builder
	sb.WriteString("🔍 *Detail Tugas*\n\n")
	sb.WriteString(fmt.Sprintf("%s\n\n", markdown.Bold(a.Title)))
	if a.Course != nil {
		sb.WriteString(fmt.Sprintf("📖 *Kelas:* %s\n", markdown.Escape(deref(a.Course, "N/A"))))
	}
	if a.ClassCode != nil && strings.TrimSpace(*a.ClassCode) != "" {
		sb.WriteString(fmt.Sprintf("🏷️ *Kode:* %s\n", markdown.Code(strings.TrimSpace(*a.ClassCode))))
	}
	dl := a.Deadline.In(wib)
	sb.WriteString(fmt.Sprintf("⏰ *Deadline:* %s WIB\n", dl.Format("Monday, 2 Jan 2006 15:04")))
	sb.WriteString(fmt.Sprintf("⏳ *Sisa:* %s\n", timeRemaining(a.Deadline, now)))
	sb.WriteString(fmt.Sprintf("📦 *Sumber:* %s\n", markdown.Escape(a.Source)))
	if isClassroom(a) {
		sb.WriteString("🔒 _Classroom read-only — status mengikuti Google Classroom_\n")
	}
	sb.WriteString(fmt.Sprintf("🆔 `%s`\n", a.ID))
	if a.Completed {
		sb.WriteString("\n✅ _Sudah selesai_\n")
	}
	return sb.String()
}

func filterDue(items []client.Assignment, from, to time.Time) []client.Assignment {
	var out []client.Assignment
	for _, a := range items {
		if !a.Open() {
			continue
		}
		if !a.Deadline.Before(from) && !a.Deadline.After(to) {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Deadline.Before(out[j].Deadline) })
	return out
}
