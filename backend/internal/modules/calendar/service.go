package calendar

import (
	"context"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"sort"
	gosync "sync"
	"time"

	"github.com/jeremi16/ressist-api/internal/config"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/modules/calendar/google"
	"github.com/jeremi16/ressist-api/internal/modules/calendar/moodle"
	"github.com/jeremi16/ressist-api/internal/modules/calendar/sync"
	"github.com/jeremi16/ressist-api/internal/pkg/classcode"
	"github.com/jeremi16/ressist-api/internal/pkg/metrics"
	"github.com/jeremi16/ressist-api/internal/pkg/text"
	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"
)

// Service wraps sync, google, moodle clients and provides calendar domain logic.
type Service struct {
	db           *gorm.DB
	cfg          *config.Config
	syncSvc      *sync.SyncService
	googleClient *google.Client
	moodleClient *moodle.Client

	flights    singleflight.Group
	running    gosync.WaitGroup
	manualWait time.Duration
}

// NewService creates a new calendar Service.
func NewService(db *gorm.DB, cfg *config.Config) *Service {
	return NewServiceWithClients(db, cfg, google.New(db, cfg), moodle.New())
}

// NewServiceWithClients creates a Service with the given provider clients.
func NewServiceWithClients(db *gorm.DB, cfg *config.Config, googleClient *google.Client, moodleClient *moodle.Client) *Service {
	return &Service{
		db:           db,
		cfg:          cfg,
		syncSvc:      sync.NewSyncService(db),
		googleClient: googleClient,
		moodleClient: moodleClient,
		manualWait:   defaultManualWait,
	}
}

// GetEnabledProviders returns enabled LMS providers for a user.
func (s *Service) GetEnabledProviders(user *models.User) []string {
	providers := make([]string, 0, 2)
	if user.MoodleEnabled && user.MoodleCalendarURL != nil && text.Dereference(user.MoodleCalendarURL, "") != "" {
		providers = append(providers, "moodle")
	}
	if user.GoogleClassroomEnabled && user.GoogleAccessToken != nil && text.Dereference(user.GoogleAccessToken, "") != "" {
		providers = append(providers, "google_classroom")
	}
	return providers
}

// FetchProviderAssignments fetches assignments from the specified provider.
// On Classroom partial success it returns the successful subset plus
// *sync.PartialFetchError so callers can persist without stale-marking.
func (s *Service) FetchProviderAssignments(ctx context.Context, provider string, user *models.User) ([]sync.AssignmentRecord, error) {
	switch provider {
	case "moodle":
		records, err := s.moodleClient.FetchMoodleAssignments(ctx, user)
		if err != nil {
			return nil, err
		}
		return convertMoodleRecords(records), nil
	case "google_classroom":
		records, _, err := s.googleClient.FetchGoogleClassroomAssignmentsWithStats(ctx, user)
		if err != nil {
			var gPartial *google.PartialFetchError
			if errors.As(err, &gPartial) {
				converted := convertGoogleRecords(gPartial.Assignments)
				sStats := &sync.FetchStats{
					TotalCourses:      gPartial.Stats.TotalCourses,
					SucceededCourses:  gPartial.Stats.SucceededCourses,
					FailedCourses:     gPartial.Stats.FailedCourses,
					FailedCourseIDs:   append([]string(nil), gPartial.Stats.FailedCourseIDs...),
					TotalCourseWork:   gPartial.Stats.TotalCourseWork,
					Kept:              gPartial.Stats.Kept,
					SkippedNoDeadline: gPartial.Stats.SkippedNoDeadline,
					SkippedPast:       gPartial.Stats.SkippedPast,
					SkippedFarFuture:  gPartial.Stats.SkippedFarFuture,
				}
				return converted, &sync.PartialFetchError{
					Assignments:   converted,
					FailedCourses: append([]string(nil), gPartial.FailedCourses...),
					Stats:         sStats,
					Err:           gPartial.Err,
				}
			}
			return nil, err
		}
		return convertGoogleRecords(records), nil
	default:
		return nil, fmt.Errorf("unsupported provider: %s", provider)
	}
}

const (
	// detachedSyncTimeout caps a sync that outlives its request.
	detachedSyncTimeout = 90 * time.Second
	// defaultManualWait is how long a request waits for its sync.
	defaultManualWait = 12 * time.Second
	// responseMargin is kept free before the request deadline, to still build
	// the response.
	responseMargin = 2 * time.Second
)

// syncResult is the result of SyncProviders.
type syncResult struct {
	sources   []calendarSourceInfo
	created   []newAssignmentInfo
	succeeded int
	failed    int
}

// syncDetached syncs in the background and waits a limited time for the
// result; false means the sync is still running. Tied to the request, an
// account with many courses hit the request timeout on every attempt and never
// got anything stored. Concurrent calls for one user share one sync.
func (s *Service) syncDetached(ctx context.Context, user *models.User, providers []string) (syncResult, bool) {
	wait := s.manualWait
	if deadline, ok := ctx.Deadline(); ok {
		wait = min(wait, time.Until(deadline)-responseMargin)
	}
	timer := time.NewTimer(max(wait, 0))
	defer timer.Stop()

	// The sync writes to its user; the caller keeps reading the original.
	own := *user
	flight := s.flights.DoChan(user.ID, func() (interface{}, error) {
		syncCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), detachedSyncTimeout)
		defer cancel()
		var r syncResult
		r.sources, r.created, r.succeeded, r.failed = s.SyncProviders(syncCtx, &own, providers)
		return r, nil
	})
	done := make(chan syncResult, 1)
	s.running.Add(1)
	go func() {
		defer s.running.Done()
		result, _ := (<-flight).Val.(syncResult)
		done <- result
	}()

	select {
	case result := <-done:
		return result, true
	case <-timer.C:
	case <-ctx.Done():
	}
	return syncResult{}, false
}

// SyncUser syncs all given providers like a forced refresh does; false means
// the sync continues in the background.
func (s *Service) SyncUser(ctx context.Context, user *models.User, providers []string) (sync.Outcome, bool) {
	result, done := s.syncDetached(ctx, user, providers)
	outcome := sync.Outcome{Succeeded: result.succeeded, Created: make([]sync.NewAssignmentInfo, 0, len(result.created))}
	for _, source := range result.sources {
		outcome.TotalEvents += source.Count
	}
	for _, n := range result.created {
		outcome.Created = append(outcome.Created, sync.NewAssignmentInfo(n))
	}
	return outcome, done
}

// Wait blocks until background syncs are done or ctx ends. Call it after the
// HTTP server has stopped.
func (s *Service) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		s.running.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// SyncProviders syncs data from all providers, persisting to DB.
// Returns sourceInfo, newAssignments, successfulSources, failedSources.
func (s *Service) SyncProviders(ctx context.Context, user *models.User, providers []string) ([]calendarSourceInfo, []newAssignmentInfo, int, int) {
	sourceInfo := make([]calendarSourceInfo, 0, len(providers))
	newAssignments := make([]newAssignmentInfo, 0)
	successfulSources, failedSources := 0, 0
	var fetched []sync.AssignmentRecord

	for _, provider := range providers {
		started := time.Now()
		info, records, created, err := s.syncProvider(ctx, user, provider)
		metrics.LMSSyncDuration.WithLabelValues(provider).Observe(time.Since(started).Seconds())
		s.recordOutcome(ctx, user.ID, provider, err)
		if err != nil {
			code := syncErrorCode(err)
			metrics.LMSSyncTotal.WithLabelValues(provider, code).Inc()
			log.Printf("[calendar] sync failed provider=%s user=%s code=%s err=%v", provider, user.ID, code, err)
			sourceInfo = append(sourceInfo, calendarSourceInfo{Provider: provider, Error: code})
			failedSources++
			continue
		}
		result := "success"
		if info.Partial {
			result = "partial"
		}
		metrics.LMSSyncTotal.WithLabelValues(provider, result).Inc()
		fetched = append(fetched, records...)
		for _, n := range created {
			newAssignments = append(newAssignments, newAssignmentInfo(n))
		}
		sourceInfo = append(sourceInfo, info)
		successfulSources++
	}

	if successfulSources > 0 {
		s.MergeAvailableClassCodes(ctx, user.ID, fetched)
	}
	return sourceInfo, newAssignments, successfulSources, failedSources
}

// syncProvider fetches and stores one provider. A panic becomes an error: this
// runs outside a request, where it would take the whole process down.
func (s *Service) syncProvider(ctx context.Context, user *models.User, provider string) (info calendarSourceInfo, records []sync.AssignmentRecord, created []sync.NewAssignmentInfo, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v\n%s", r, debug.Stack())
		}
	}()

	records, err = s.FetchProviderAssignments(ctx, provider, user)
	info = calendarSourceInfo{Provider: provider, Count: len(records), Success: true}
	persist := s.syncSvc.PersistAssignments
	var partial *sync.PartialFetchError
	if errors.As(err, &partial) {
		log.Printf("[calendar] partial fetch provider=%s user=%s kept=%d failedCourses=%v err=%v",
			provider, user.ID, len(records), partial.FailedCourses, partial.Err)
		// The failed courses were not read, so their stored tasks must not be
		// treated as gone.
		persist = s.syncSvc.PersistAssignmentsWithoutStale
		info.Partial, info.Error = true, "partial"
		info.FailedCourses = append([]string(nil), partial.FailedCourses...)
		if partial.Stats != nil {
			info.TotalCourseWork = partial.Stats.TotalCourseWork
			info.SkippedNoDeadline = partial.Stats.SkippedNoDeadline
			info.SkippedPast = partial.Stats.SkippedPast
			info.SkippedFarFuture = partial.Stats.SkippedFarFuture
		}
	} else if err != nil {
		return info, nil, nil, err
	}

	created, err = persist(ctx, user.ID, provider, records, user.CourseAliases)
	return info, records, created, err
}

// syncErrorCode maps an error to the code that is stored and sent to clients.
// The error itself stays in the log.
func syncErrorCode(err error) string {
	if errors.Is(err, google.ErrReauthRequired) || errors.Is(err, moodle.ErrNotCalendar) {
		return models.SyncErrorReauth
	}
	return models.SyncErrorFetch
}

// recordOutcome stores the result of one provider sync. It must also work when
// the sync failed because its context ended.
func (s *Service) recordOutcome(ctx context.Context, userID, provider string, syncErr error) {
	if syncErr != nil && errors.Is(ctx.Err(), context.Canceled) {
		return // Shutdown, which says nothing about the account.
	}
	prefix, lastSynced := "moodle", "moodle_last_synced_at"
	if provider == "google_classroom" {
		prefix, lastSynced = "google", "google_classroom_last_synced_at"
	}
	now := time.Now().UTC()
	updates := map[string]interface{}{
		prefix + "_sync_error": "", prefix + "_sync_failed_at": nil, prefix + "_sync_failures": 0,
		lastSynced: now, "lms_last_synced_at": now,
	}
	if syncErr != nil {
		updates = map[string]interface{}{
			prefix + "_sync_error":     syncErrorCode(syncErr),
			prefix + "_sync_failed_at": now,
			prefix + "_sync_failures":  gorm.Expr(prefix + "_sync_failures + 1"),
		}
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.db.WithContext(ctx).Model(&models.User{}).Where("id = ?", userID).Updates(updates).Error; err != nil {
		log.Printf("[calendar] storing the sync outcome failed provider=%s user=%s err=%v", provider, userID, err)
	}
}

// MergeAvailableClassCodes adds the class codes found in records to the choices
// offered to the user.
func (s *Service) MergeAvailableClassCodes(ctx context.Context, userID string, records []sync.AssignmentRecord) {
	newClassCodes := make(map[string]bool)
	for _, record := range records {
		if record.ClassCode != nil && *record.ClassCode != "" {
			newClassCodes[*record.ClassCode] = true
		}
	}
	if len(newClassCodes) == 0 {
		return
	}

	var user models.User
	if err := s.db.WithContext(ctx).Where("id = ?", userID).First(&user).Error; err != nil {
		return
	}

	existingCodes := make(map[string]bool)
	if user.AvailableClassCodes != "" && user.AvailableClassCodes != "[]" {
		codes := classcode.ParseArray(user.AvailableClassCodes)
		for _, code := range codes {
			existingCodes[code] = true
		}
	}

	merged := false
	for code := range newClassCodes {
		if !existingCodes[code] {
			existingCodes[code] = true
			merged = true
		}
	}

	if merged {
		codes := make([]string, 0, len(existingCodes))
		for code := range existingCodes {
			codes = append(codes, code)
		}
		sort.Strings(codes)
		jsonCodes := classcode.ToJSON(codes)
		s.db.WithContext(ctx).Model(&models.User{}).Where("id = ?", userID).Update("available_class_codes", jsonCodes)
	}
}

// SyncService returns the underlying sync service (for external use).
func (s *Service) SyncService() *sync.SyncService { return s.syncSvc }

// GoogleClient returns the google client.
func (s *Service) GoogleClient() *google.Client { return s.googleClient }

// MoodleClient returns the moodle client.
func (s *Service) MoodleClient() *moodle.Client { return s.moodleClient }

// Helpers to convert between package-specific AssignmentRecord types.

func convertGoogleRecords(in []google.AssignmentRecord) []sync.AssignmentRecord {
	out := make([]sync.AssignmentRecord, len(in))
	for i, r := range in {
		out[i] = sync.AssignmentRecord{
			Title:       r.Title,
			Course:      r.Course,
			ClassCode:   r.ClassCode,
			Description: r.Description,
			URL:         r.URL,
			Deadline:    r.Deadline,
			ExternalID:  r.ExternalID,
			Source:      r.Source,
			IsCompleted: r.IsCompleted,

			CompletionUnknown: r.CompletionUnknown,
		}
	}
	return out
}

func convertMoodleRecords(in []moodle.AssignmentRecord) []sync.AssignmentRecord {
	out := make([]sync.AssignmentRecord, len(in))
	for i, r := range in {
		out[i] = sync.AssignmentRecord{
			Title:       r.Title,
			Course:      r.Course,
			ClassCode:   r.ClassCode,
			Description: r.Description,
			URL:         r.URL,
			Deadline:    r.Deadline,
			ExternalID:  r.ExternalID,
			Source:      r.Source,
		}
	}
	return out
}
