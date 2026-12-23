package google

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jeremi16/ressist-api/internal/config"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/pkg/secretbox"
	"github.com/jeremi16/ressist-api/internal/pkg/text"
	"github.com/jeremi16/ressist-api/internal/pkg/urlutil"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	upcomingWindowDays = 60
	// recentPastDays keeps just-expired work in the result so its submission
	// state is still read. Dropping it at the deadline made the sync treat it
	// as gone and record it as done, whether or not it was handed in.
	recentPastDays = 7
)

// maxPages bounds every paginated Google Classroom list call. A page holds up
// to 100 records, so 50 pages = 5.000 records per collection. Without this cap
// the record count is set entirely by the contents of the caller's account.
const maxPages = 50

// ErrReauthRequired means Google no longer accepts the stored grant and only
// the user can fix it, by connecting the account again.
var ErrReauthRequired = errors.New("google re-authentication required")

// CourseFetchStats carries observability counters so callers can explain
// why tasks were skipped instead of silently returning empty.
type CourseFetchStats struct {
	TotalCourses      int
	SucceededCourses  int
	FailedCourses     int
	FailedCourseIDs   []string
	TotalCourseWork   int
	Kept              int
	SkippedNoDeadline int
	SkippedPast       int
	SkippedFarFuture  int
}

// PartialFetchError is returned when some courses succeeded while others
// failed. Assignments holds the successful subset — callers must persist it
// WITHOUT stale-marking to avoid completing tasks from failed courses.
type PartialFetchError struct {
	Assignments   []AssignmentRecord
	FailedCourses []string
	Stats         *CourseFetchStats
	Err           error
}

func (e *PartialFetchError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return "partial fetch: some classroom courses failed"
}

func (e *PartialFetchError) Unwrap() error { return e.Err }

// AssignmentRecord mirrors sync.AssignmentRecord for google package isolation.
type AssignmentRecord struct {
	Title       string
	Course      string
	ClassCode   *string
	Description *string
	URL         *string
	Deadline    time.Time
	ExternalID  string
	Source      string
	IsCompleted bool
	// CompletionUnknown is set when the submission state could not be read.
	// IsCompleted is then meaningless and must not overwrite a stored state.
	CompletionUnknown bool
}

// GoogleCourse represents a Google Classroom course.
type GoogleCourse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// GoogleCoursesResponse represents paginated courses response.
type GoogleCoursesResponse struct {
	Courses       []GoogleCourse `json:"courses"`
	NextPageToken string         `json:"nextPageToken"`
}

// GoogleDate represents due date.
type GoogleDate struct {
	Year  int `json:"year"`
	Month int `json:"month"`
	Day   int `json:"day"`
}

// GoogleTimeOfDay represents due time.
type GoogleTimeOfDay struct {
	Hours   int `json:"hours"`
	Minutes int `json:"minutes"`
}

// GoogleCourseWork represents a coursework item.
type GoogleCourseWork struct {
	ID            string           `json:"id"`
	Title         string           `json:"title"`
	Description   string           `json:"description"`
	CourseID      string           `json:"courseId"`
	DueDate       *GoogleDate      `json:"dueDate"`
	DueTime       *GoogleTimeOfDay `json:"dueTime"`
	CourseWorkURL string           `json:"alternateLink"`
}

// GoogleCourseWorkResponse represents paginated coursework response.
type GoogleCourseWorkResponse struct {
	CourseWork    []GoogleCourseWork `json:"courseWork"`
	NextPageToken string             `json:"nextPageToken"`
}

// StudentSubmission represents a Google Classroom submission state.
type StudentSubmission struct {
	ID            string   `json:"id"`
	CourseID      string   `json:"courseId"`
	CourseWorkID  string   `json:"courseWorkId"`
	State         string   `json:"state"` // NEW, CREATED, TURNED_IN, RETURNED, RECLAIMED_BY_STUDENT
	Late          bool     `json:"late"`
	AssignedGrade *float64 `json:"assignedGrade"`
}

type StudentSubmissionsResponse struct {
	StudentSubmissions []StudentSubmission `json:"studentSubmissions"`
	NextPageToken      string              `json:"nextPageToken"`
}

// Client handles Google Classroom API interactions.
type Client struct {
	db   *gorm.DB
	cfg  *config.Config
	http *http.Client
	// sf serialises token refresh per user within this process. Without it,
	// two concurrent requests both observe an expired token, both call Google,
	// and both write — the loser either clobbers the winner or, when Google
	// rotates the refresh token, leaves an orphaned exchange behind.
	sf singleflight.Group
}

// New creates a new Google Client.
func New(db *gorm.DB, cfg *config.Config) *Client {
	return NewWithHTTPClient(db, cfg, &http.Client{Timeout: 12 * time.Second})
}

// NewWithHTTPClient is New with the client used for every Google call.
func NewWithHTTPClient(db *gorm.DB, cfg *config.Config, httpClient *http.Client) *Client {
	return &Client{db: db, cfg: cfg, http: httpClient}
}

// FetchGoogleClassroomAssignments fetches assignments from Google Classroom.
func (c *Client) FetchGoogleClassroomAssignments(ctx context.Context, user *models.User) ([]AssignmentRecord, error) {
	records, _, err := c.FetchGoogleClassroomAssignmentsWithStats(ctx, user)
	return records, err
}

// FetchGoogleClassroomAssignmentsWithStats is the observability-aware variant.
// On partial success it returns the successful subset plus *PartialFetchError.
func (c *Client) FetchGoogleClassroomAssignmentsWithStats(ctx context.Context, user *models.User) ([]AssignmentRecord, *CourseFetchStats, error) {
	accessToken, err := c.EnsureGoogleAccessToken(ctx, user)
	if err != nil {
		return nil, nil, err
	}

	courses, err := c.FetchGoogleCourses(ctx, accessToken)
	if err != nil {
		return nil, nil, err
	}
	if len(courses) == 0 {
		return []AssignmentRecord{}, &CourseFetchStats{}, nil
	}

	return c.FetchAssignmentsFromCoursesWithStats(ctx, accessToken, courses)
}

// FetchAssignmentsFromCourses fetches assignments from all courses concurrently.
// On partial success it returns the successful subset plus *PartialFetchError
// (callers that ignore the subset keep the old strict-abort behaviour).
// When no course could be read it returns nil + error.
func (c *Client) FetchAssignmentsFromCourses(ctx context.Context, accessToken string, courses []GoogleCourse) ([]AssignmentRecord, error) {
	records, _, err := c.FetchAssignmentsFromCoursesWithStats(ctx, accessToken, courses)
	return records, err
}

// FetchAssignmentsFromCoursesWithStats fetches assignments from all courses concurrently.
// One failing course no longer cancels the others (WaitGroup, no errgroup
// cancellation) so a single 403/404 does not wipe out every other course.
func (c *Client) FetchAssignmentsFromCoursesWithStats(ctx context.Context, accessToken string, courses []GoogleCourse) ([]AssignmentRecord, *CourseFetchStats, error) {
	now := time.Now()
	cutoff := now.Add(time.Hour * 24 * upcomingWindowDays)
	oldest := now.Add(-time.Hour * 24 * recentPastDays)

	stats := &CourseFetchStats{TotalCourses: len(courses)}
	// Concurrency for courseWork fetching.
	concurrency := 5
	sem := make(chan struct{}, concurrency)
	var mu sync.Mutex
	var wg sync.WaitGroup
	assignments := make([]AssignmentRecord, 0, 64)

	for _, course := range courses {
		course := course
		// Bound concurrency without blocking shutdown forever on ctx cancel.
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			mu.Lock()
			stats.FailedCourses++
			stats.FailedCourseIDs = append(stats.FailedCourseIDs, course.ID)
			mu.Unlock()
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			courseWorks, err := c.FetchGoogleCourseWork(ctx, accessToken, course.ID)
			if err != nil {
				log.Printf("[google] FetchGoogleCourseWork failed course=%s err=%v", course.ID, err)
				mu.Lock()
				stats.FailedCourses++
				stats.FailedCourseIDs = append(stats.FailedCourseIDs, course.ID)
				mu.Unlock()
				return
			}
			mu.Lock()
			stats.SucceededCourses++
			stats.TotalCourseWork += len(courseWorks)
			mu.Unlock()
			var local []AssignmentRecord
			var skippedNoDeadline, skippedPast, skippedFar int
			for _, work := range courseWorks {
				deadline, ok := convertGoogleDeadline(work.DueDate, work.DueTime)
				if !ok {
					skippedNoDeadline++
					continue
				}
				if !deadline.After(oldest) {
					skippedPast++
					continue
				}
				if !deadline.Before(cutoff) {
					skippedFar++
					continue
				}
				isCompleted, completionUnknown := false, false
				subs, err := c.FetchStudentSubmissions(ctx, accessToken, course.ID, work.ID)
				if err != nil {
					completionUnknown = true
					// 403 = the user never granted the submissions scope; expected.
					if !strings.Contains(err.Error(), "status=403") {
						log.Printf("[google] FetchStudentSubmissions failed course=%s work=%s err=%v", course.ID, work.ID, err)
					}
				}
				for _, sub := range subs {
					if sub.State == "TURNED_IN" || sub.State == "RETURNED" || sub.AssignedGrade != nil {
						isCompleted = true
						break
					}
				}
				workURL := strings.TrimSpace(work.CourseWorkURL)
				if workURL == "" {
					workURL = fmt.Sprintf(
						"https://classroom.google.com/c/%s/a/%s/details",
						url.PathEscape(work.CourseID),
						url.PathEscape(work.ID),
					)
				}
				// Defence in depth: only store http(s) URLs in a column that
				// clients render as an anchor.
				if _, err := urlutil.ValidateOutboundHTTPURL(workURL, false); err != nil {
					workURL = ""
				}
				local = append(local, AssignmentRecord{
					Title:       text.DefaultString(work.Title, "Untitled Assignment"),
					Course:      text.DefaultString(course.Name, "Unknown Course"),
					Description: text.NullableStringPointer(work.Description),
					URL:         text.NullableStringPointer(workURL),
					Deadline:    deadline.UTC(),
					ExternalID:  work.ID,
					Source:      "google_classroom",
					IsCompleted: isCompleted,

					CompletionUnknown: completionUnknown,
				})
			}
			mu.Lock()
			stats.SkippedNoDeadline += skippedNoDeadline
			stats.SkippedPast += skippedPast
			stats.SkippedFarFuture += skippedFar
			stats.Kept += len(local)
			if len(local) > 0 {
				assignments = append(assignments, local...)
			}
			mu.Unlock()
		}()
	}
	wg.Wait()

	sortAssignmentsByDeadline(assignments)

	if stats.FailedCourses > 0 {
		log.Printf("[google] partial fetch courses=%d ok=%d failed=%d kept=%d skipped(noDeadline=%d past=%d far=%d) failedIDs=%v",
			stats.TotalCourses, stats.SucceededCourses, stats.FailedCourses, stats.Kept,
			stats.SkippedNoDeadline, stats.SkippedPast, stats.SkippedFarFuture, stats.FailedCourseIDs)
	} else {
		log.Printf("[google] fetch ok courses=%d coursework=%d kept=%d skipped(noDeadline=%d past=%d far=%d)",
			stats.TotalCourses, stats.TotalCourseWork, stats.Kept,
			stats.SkippedNoDeadline, stats.SkippedPast, stats.SkippedFarFuture)
	}

	// Nothing upcoming in the courses that were read is a valid result, not a
	// failure. A sync that ran out of time with nothing to show is retried.
	if stats.FailedCourses > 0 && (stats.SucceededCourses == 0 || len(assignments) == 0 && ctx.Err() != nil) {
		return nil, stats, fmt.Errorf("google classroom fetch failed for %d course(s): %v", stats.FailedCourses, stats.FailedCourseIDs)
	}
	if stats.FailedCourses > 0 {
		return assignments, stats, &PartialFetchError{
			Assignments:   assignments,
			FailedCourses: append([]string(nil), stats.FailedCourseIDs...),
			Stats:         stats,
			Err:           fmt.Errorf("google classroom partial failure: %d/%d courses failed", stats.FailedCourses, stats.TotalCourses),
		}
	}

	return assignments, stats, nil
}

// FetchGoogleCourses fetches all active courses from Google Classroom.
func (c *Client) FetchGoogleCourses(ctx context.Context, accessToken string) ([]GoogleCourse, error) {
	courses := make([]GoogleCourse, 0, 16)
	pageToken := ""

	for page := 0; ; page++ {
		if page >= maxPages {
			return nil, fmt.Errorf("google courses pagination exceeded %d pages", maxPages)
		}
		endpoint := "https://classroom.googleapis.com/v1/courses?pageSize=100&courseStates=ACTIVE"
		if pageToken != "" {
			endpoint += "&pageToken=" + url.QueryEscape(pageToken)
		}

		var response GoogleCoursesResponse
		if err := c.FetchGoogleJSON(ctx, endpoint, accessToken, &response); err != nil {
			return nil, err
		}
		courses = append(courses, response.Courses...)

		if response.NextPageToken == "" {
			break
		}
		if response.NextPageToken == pageToken {
			log.Printf("[google] duplicate NextPageToken detected, breaking pagination")
			break
		}
		pageToken = response.NextPageToken
	}

	return courses, nil
}

// FetchGoogleCourseWork fetches all coursework for a course.
func (c *Client) FetchGoogleCourseWork(ctx context.Context, accessToken string, courseID string) ([]GoogleCourseWork, error) {
	works := make([]GoogleCourseWork, 0, 32)
	pageToken := ""

	for page := 0; ; page++ {
		if page >= maxPages {
			return nil, fmt.Errorf("google coursework pagination exceeded %d pages course=%s", maxPages, courseID)
		}
		endpoint := fmt.Sprintf(
			"https://classroom.googleapis.com/v1/courses/%s/courseWork?pageSize=100&courseWorkStates=PUBLISHED",
			url.PathEscape(courseID),
		)
		if pageToken != "" {
			endpoint += "&pageToken=" + url.QueryEscape(pageToken)
		}

		var response GoogleCourseWorkResponse
		if err := c.FetchGoogleJSON(ctx, endpoint, accessToken, &response); err != nil {
			return nil, err
		}
		works = append(works, response.CourseWork...)

		if response.NextPageToken == "" {
			break
		}
		if response.NextPageToken == pageToken {
			log.Printf("[google] duplicate NextPageToken detected, breaking pagination course=%s", courseID)
			break
		}
		pageToken = response.NextPageToken
	}

	return works, nil
}

// FetchStudentSubmissions fetches submission states for a coursework.
func (c *Client) FetchStudentSubmissions(ctx context.Context, accessToken, courseID, courseWorkID string) ([]StudentSubmission, error) {
	subs := make([]StudentSubmission, 0, 8)
	pageToken := ""
	for page := 0; ; page++ {
		if page >= maxPages {
			return nil, fmt.Errorf("google submissions pagination exceeded %d pages course=%s work=%s", maxPages, courseID, courseWorkID)
		}
		endpoint := fmt.Sprintf(
			"https://classroom.googleapis.com/v1/courses/%s/courseWork/%s/studentSubmissions?pageSize=100",
			url.PathEscape(courseID), url.PathEscape(courseWorkID),
		)
		if pageToken != "" {
			endpoint += "&pageToken=" + url.QueryEscape(pageToken)
		}
		var resp StudentSubmissionsResponse
		if err := c.FetchGoogleJSON(ctx, endpoint, accessToken, &resp); err != nil {
			return nil, err
		}
		subs = append(subs, resp.StudentSubmissions...)
		if resp.NextPageToken == "" {
			break
		}
		if resp.NextPageToken == pageToken {
			log.Printf("[google] duplicate NextPageToken submissions course=%s work=%s", courseID, courseWorkID)
			break
		}
		pageToken = resp.NextPageToken
	}
	return subs, nil
}

// FetchGoogleJSON makes authenticated request to Google API.
func (c *Client) FetchGoogleJSON(ctx context.Context, endpoint string, accessToken string, target interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		err := fmt.Errorf("google api failed: status=%d body=%s", resp.StatusCode, string(body))
		// The second case is a user who unticked Classroom on the consent page.
		if resp.StatusCode == http.StatusUnauthorized ||
			resp.StatusCode == http.StatusForbidden && strings.Contains(string(body), "ACCESS_TOKEN_SCOPE_INSUFFICIENT") {
			return fmt.Errorf("%w: %w", ErrReauthRequired, err)
		}
		return err
	}

	return json.NewDecoder(resp.Body).Decode(target)
}

// EnsureGoogleAccessToken ensures valid Google access token (refreshes if needed).
//
// The decision is based on the expiry in the caller's *models.User, which may
// be stale, so the refresh runs under a per-user singleflight with a fresh
// read of the row. Concurrent callers for the same user collapse into one
// outbound token exchange.
func (c *Client) EnsureGoogleAccessToken(ctx context.Context, user *models.User) (string, error) {
	v, err, _ := c.sf.Do("gtok:"+user.ID, func() (interface{}, error) {
		// Re-read so we never act on a struct the caller loaded earlier.
		var fresh models.User
		if err := c.db.WithContext(ctx).Where("id = ?", user.ID).First(&fresh).Error; err != nil {
			return "", err
		}
		token, err := c.ensureGoogleAccessTokenLocked(ctx, &fresh)
		if err != nil {
			return "", err
		}
		// Reflect any refresh back into the caller's struct so subsequent
		// calls in the same request do not try again.
		*user = fresh
		return token, nil
	})
	if err != nil {
		return "", err
	}
	token, _ := v.(string)
	if token == "" {
		return "", fmt.Errorf("google access token is not configured")
	}
	return token, nil
}

func (c *Client) ensureGoogleAccessTokenLocked(ctx context.Context, user *models.User) (string, error) {
	accessToken := text.Dereference(user.GoogleAccessToken, "")
	if accessToken == "" {
		return "", fmt.Errorf("google access token is not configured")
	}

	// Token still valid
	if user.GoogleTokenExpiry == nil || time.Now().Before(user.GoogleTokenExpiry.Add(-1*time.Minute)) {
		return accessToken, nil
	}

	// Try to refresh token
	return c.RefreshGoogleToken(ctx, user, accessToken)
}

// RefreshGoogleToken refreshes Google OAuth token.
func (c *Client) RefreshGoogleToken(ctx context.Context, user *models.User, currentToken string) (string, error) {
	refreshToken := text.Dereference(user.GoogleRefreshToken, "")
	if refreshToken == "" {
		return "", fmt.Errorf("%w: no refresh token", ErrReauthRequired)
	}

	if c.cfg == nil || c.cfg.GoogleClientID == "" || c.cfg.GoogleClientSecret == "" {
		return "", fmt.Errorf("google oauth config missing - cannot refresh")
	}

	oauthConfig := oauth2.Config{
		ClientID:     c.cfg.GoogleClientID,
		ClientSecret: c.cfg.GoogleClientSecret,
		Endpoint:     google.Endpoint,
	}

	seedToken := &oauth2.Token{
		AccessToken:  currentToken,
		RefreshToken: refreshToken,
	}
	if user.GoogleTokenExpiry != nil {
		seedToken.Expiry = user.GoogleTokenExpiry.UTC()
	}

	// Without this oauth2 uses http.DefaultClient, which has no timeout.
	ctx = context.WithValue(ctx, oauth2.HTTPClient, c.http)
	refreshed, err := oauthConfig.TokenSource(ctx, seedToken).Token()
	if err != nil {
		var retrieveErr *oauth2.RetrieveError
		if errors.As(err, &retrieveErr) && retrieveErr.ErrorCode == "invalid_grant" {
			return "", fmt.Errorf("%w: %w", ErrReauthRequired, err)
		}
		return "", err
	}
	if text.Dereference(&refreshed.AccessToken, "") == "" {
		return "", fmt.Errorf("empty access token after refresh")
	}

	if err := c.UpdateGoogleTokens(ctx, user, refreshed); err != nil {
		return "", err
	}

	return text.Dereference(user.GoogleAccessToken, ""), nil
}

// UpdateGoogleTokens stores refreshed tokens.
//
// The row is locked and its token compared with the one that was refreshed, so
// a concurrent refresher (another replica) or a disconnect is never
// overwritten; its result is adopted instead. The comparison is done here and
// not in SQL because the stored value may be encrypted.
func (c *Client) UpdateGoogleTokens(ctx context.Context, user *models.User, token *oauth2.Token) error {
	return c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var fresh models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", user.ID).First(&fresh).Error; err != nil {
			return err
		}
		stored := text.Dereference(fresh.GoogleAccessToken, "")
		if stored != text.Dereference(user.GoogleAccessToken, "") {
			if stored == "" {
				return fmt.Errorf("google account was disconnected during the token refresh")
			}
			*user = fresh
			return nil
		}

		fresh.GoogleAccessToken = &token.AccessToken
		if !token.Expiry.IsZero() {
			expiry := token.Expiry.UTC()
			fresh.GoogleTokenExpiry = &expiry
		}
		if token.RefreshToken != "" {
			fresh.GoogleRefreshToken = &token.RefreshToken
		}
		// Map updates bypass the "secret" serializer, hence Seal.
		updates := map[string]interface{}{"google_token_expiry": fresh.GoogleTokenExpiry}
		for column, value := range map[string]*string{
			"google_access_token": fresh.GoogleAccessToken, "google_refresh_token": fresh.GoogleRefreshToken,
		} {
			if value == nil {
				continue
			}
			sealed, err := secretbox.Seal(*value)
			if err != nil {
				return err
			}
			updates[column] = sealed
		}
		if err := tx.Model(&models.User{}).Where("id = ?", user.ID).Updates(updates).Error; err != nil {
			return err
		}
		*user = fresh
		return nil
	})
}

// Helpers

func convertGoogleDeadline(dueDate *GoogleDate, dueTime *GoogleTimeOfDay) (time.Time, bool) {
	if dueDate == nil || dueDate.Year == 0 || dueDate.Month == 0 || dueDate.Day == 0 {
		return time.Time{}, false
	}

	hours := 23
	minutes := 59
	if dueTime != nil {
		if dueTime.Hours >= 0 && dueTime.Hours <= 23 {
			hours = dueTime.Hours
		}
		if dueTime.Minutes >= 0 && dueTime.Minutes <= 59 {
			minutes = dueTime.Minutes
		}
	}

	return time.Date(dueDate.Year, time.Month(dueDate.Month), dueDate.Day, hours, minutes, 0, 0, time.UTC), true
}

func sortAssignmentsByDeadline(assignments []AssignmentRecord) {
	sort.Slice(assignments, func(i, j int) bool {
		return assignments[i].Deadline.Before(assignments[j].Deadline)
	})
}
