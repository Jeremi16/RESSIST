package moodle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/modules/calendar/ics"
	"github.com/jeremi16/ressist-api/internal/pkg/classcode"
	"github.com/jeremi16/ressist-api/internal/pkg/text"
	"github.com/jeremi16/ressist-api/internal/pkg/urlutil"
)

const upcomingWindowDays = 60

// ErrNotCalendar means the URL answered with something other than a calendar,
// usually because its token is no longer valid.
var ErrNotCalendar = errors.New("moodle did not return a calendar")

// maxCalendarBytes caps how much of a Moodle ICS export we will read.
const maxCalendarBytes = 8 << 20 // 8 MiB

// privateCIDRs lists address ranges that must never be reachable through a
// user-supplied URL. Loopback, RFC1918, link-local (which includes the
// 169.254.169.254 cloud metadata endpoint), IPv6 loopback, unique-local, and
// IPv6 link-local.
var privateCIDRs = mustParseCIDRs(
	"127.0.0.0/8",
	"10.0.0.0/8",
	"172.16.0.0/12",
	"192.168.0.0/16",
	"169.254.0.0/16",
	"0.0.0.0/8",
	"100.64.0.0/10",
	"::1/128",
	"fc00::/7",
	"fe80::/10",
)

func mustParseCIDRs(raw ...string) []*net.IPNet {
	nets := make([]*net.IPNet, 0, len(raw))
	for _, cidr := range raw {
		_, block, err := net.ParseCIDR(cidr)
		if err != nil {
			panic("moodle: invalid CIDR " + cidr)
		}
		nets = append(nets, block)
	}
	return nets
}

func isPrivateIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	for _, block := range privateCIDRs {
		if block.Contains(ip) {
			return true
		}
	}
	return false
}

// outboundClient is the only HTTP client used for user-supplied URLs.
//
// The dial Control hook runs *after* DNS resolution, so a hostname that
// resolves to a private address is rejected even though the URL itself looks
// public. This is what closes the DNS-rebinding gap left by
// urlutil.ValidateOutboundHTTPURL.
var outboundClient = &http.Client{
	Timeout: 12 * time.Second,
	Transport: &http.Transport{
		Proxy: nil, // never honour HTTP_PROXY: it would bypass the dial guard
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
			Control: func(network, address string, _ syscall.RawConn) error {
				host, _, err := net.SplitHostPort(address)
				if err != nil {
					return fmt.Errorf("egress blocked: unparsable address %q", address)
				}
				ip := net.ParseIP(host)
				if ip == nil || isPrivateIP(ip) {
					return fmt.Errorf("egress blocked: %s", address)
				}
				return nil
			},
		}).DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("too many redirects")
		}
		// Each hop is a fresh user-controlled URL; validate it too.
		_, err := urlutil.ValidateOutboundHTTPURL(req.URL.String(), true)
		return err
	},
}

// AssignmentRecord mirrors sync.AssignmentRecord for moodle package isolation.
type AssignmentRecord struct {
	Title       string
	Course      string
	ClassCode   *string
	Description *string
	URL         *string
	Deadline    time.Time
	ExternalID  string
	Source      string
}

// MoodleCalendarEvent alias for ics event.
type MoodleCalendarEvent = ics.MoodleCalendarEvent

// Client handles Moodle calendar interactions.
type Client struct {
	http *http.Client
}

// New creates a new Moodle Client.
func New() *Client {
	return NewWithHTTPClient(outboundClient)
}

// NewWithHTTPClient is New with a custom client. Production code must use New:
// only outboundClient refuses private addresses.
func NewWithHTTPClient(httpClient *http.Client) *Client {
	return &Client{http: httpClient}
}

// FetchMoodleAssignments fetches assignments from Moodle calendar.
func (c *Client) FetchMoodleAssignments(ctx context.Context, user *models.User) ([]AssignmentRecord, error) {
	if user.MoodleCalendarURL == nil || text.Dereference(user.MoodleCalendarURL, "") == "" {
		return nil, fmt.Errorf("moodle calendar URL is not configured")
	}

	rawICS, err := c.FetchMoodleCalendar(ctx, *user.MoodleCalendarURL)
	if err != nil {
		return nil, err
	}

	return c.ParseMoodleEvents(rawICS, user), nil
}

// FetchMoodleCalendar makes HTTP request to fetch Moodle calendar.
func (c *Client) FetchMoodleCalendar(ctx context.Context, calendarURL string) (string, error) {
	// Validate before dialing. This must live here rather than only in the
	// HTTP handler because the cron path (lmssync -> SyncProviders ->
	// FetchMoodleAssignments) never passes through a handler, and because
	// rows already in the database may hold a URL saved before validation
	// existed.
	if _, err := urlutil.ValidateOutboundHTTPURL(calendarURL, true); err != nil {
		return "", fmt.Errorf("moodle calendar url rejected: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(calendarURL), nil)
	if err != nil {
		return "", errors.New("moodle calendar url is invalid")
	}
	req.Header.Set("User-Agent", "ressist-api/1.0")

	resp, err := c.http.Do(req)
	if err != nil {
		// A *url.Error prints the URL, whose authtoken opens the calendar.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return "", fmt.Errorf("moodle fetch failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("moodle fetch failed: status=%d", resp.StatusCode)
	}

	// Cap the read: an ICS export is small, and an unbounded io.ReadAll lets
	// the upstream dictate how much memory this process spends.
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxCalendarBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxCalendarBytes {
		return "", fmt.Errorf("moodle calendar exceeds %d bytes", maxCalendarBytes)
	}
	// Moodle answers 200 "Invalid authentication" once the token was reset.
	// Read as a calendar that is an empty one, so it must be told apart.
	if raw := string(data); strings.TrimSpace(raw) == "" || strings.Contains(raw, "BEGIN:V") {
		return raw, nil
	}
	return "", ErrNotCalendar
}

// ParseMoodleEvents parses ICS data and filters by user class.
func (c *Client) ParseMoodleEvents(rawICS string, user *models.User) []AssignmentRecord {
	parsedEvents := ics.ParseMoodleICS(rawICS)
	now := time.Now()
	cutoff := now.Add(time.Hour * 24 * upcomingWindowDays)

	// Same precedence as classcode.FilterWithCourseClass: once any per-course
	// filter exists the global class no longer applies. Dropping events here
	// regardless would hide the very class the per-course filter asks for.
	globalClass := user.ClassCode
	if len(classcode.ParseCourseClassFilters(user.CourseClassFilters)) > 0 {
		globalClass = nil
	}

	assignments := make([]AssignmentRecord, 0, len(parsedEvents))
	for _, event := range parsedEvents {
		deadline := GetEventDeadline(event)
		if !IsValidDeadline(deadline, now, cutoff) {
			continue
		}

		classCode := classcode.Extract(event.Title)
		if !ShouldIncludeForUserClass(classCode, globalClass) {
			continue
		}

		eventURL := strings.TrimSpace(event.URL)
		if eventURL == "" {
			eventURL = ExtractMoodleURLFromDescription(event.Description)
		}
		// Defence in depth: events.url is rendered as an anchor in every
		// client. Clients sanitise it today, but storing a non-http(s) scheme
		// means any future client inherits the problem. Store NULL instead.
		if eventURL != "" {
			if _, err := urlutil.ValidateOutboundHTTPURL(eventURL, false); err != nil {
				eventURL = ""
			}
		}
		assignments = append(assignments, AssignmentRecord{
			Title:       text.DefaultString(event.Title, "Untitled Assignment"),
			Course:      text.DefaultString(event.Course, "Umum"),
			ClassCode:   classCode,
			Description: text.NullableStringPointer(event.Description),
			URL:         text.NullableStringPointer(eventURL),
			Deadline:    deadline.UTC(),
			ExternalID:  event.UID,
			Source:      "moodle",
		})
	}

	SortAssignmentsByDeadline(assignments)
	return assignments
}

// GetEventDeadline returns the deadline (End time or fallback to Start).
func GetEventDeadline(event MoodleCalendarEvent) time.Time {
	if !event.End.IsZero() {
		return event.End
	}
	return event.Start
}

// IsValidDeadline checks if deadline is within the valid range.
func IsValidDeadline(deadline, now, cutoff time.Time) bool {
	return !deadline.IsZero() && deadline.After(now) && deadline.Before(cutoff)
}

// ShouldIncludeForUserClass checks if assignment should be included based on user class codes.
func ShouldIncludeForUserClass(assignmentClassCode, userClassCodesJSON *string) bool {
	if userClassCodesJSON == nil || text.Dereference(userClassCodesJSON, "") == "" {
		return true // Include all if user has no class codes set
	}
	if assignmentClassCode == nil {
		return true // Include general assignments (no class code)
	}

	selectedCodes := classcode.ParseArray(*userClassCodesJSON)
	if len(selectedCodes) == 0 {
		return true // No codes selected, include all
	}

	// Normalize comparison (RA == ra) agar konsisten dengan classcode.Filter
	normAssignment := text.Normalize(*assignmentClassCode)
	for _, code := range selectedCodes {
		if text.Normalize(code) == normAssignment {
			return true
		}
	}
	return false
}

// SortAssignmentsByDeadline sorts assignments by deadline.
func SortAssignmentsByDeadline(assignments []AssignmentRecord) {
	sort.Slice(assignments, func(i, j int) bool {
		return assignments[i].Deadline.Before(assignments[j].Deadline)
	})
}

// ExtractMoodleURLFromDescription tries to find a direct URL in ICS description text.
func ExtractMoodleURLFromDescription(description string) string {
	desc := strings.TrimSpace(description)
	if desc == "" {
		return ""
	}

	for _, token := range strings.Fields(desc) {
		candidate := strings.Trim(token, " \t\r\n<>[](){}\"',;")
		lower := strings.ToLower(candidate)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			return candidate
		}
	}

	return ""
}
