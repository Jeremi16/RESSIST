package middleware

import (
	"crypto/sha256"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

// maxVisitors bounds the memory of one limiter. Past it an arbitrary bucket is
// dropped, which at worst gives that caller a fresh budget.
const maxVisitors = 50_000

type visitor struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

type ipRateLimiter struct {
	mu          sync.Mutex
	visitors    map[string]*visitor
	limit       rate.Limit
	burst       int
	ttl         time.Duration
	lastCleanup time.Time
}

func newIPRateLimiter(limit rate.Limit, burst int, ttl time.Duration) *ipRateLimiter {
	return &ipRateLimiter{
		visitors:    make(map[string]*visitor),
		limit:       limit,
		burst:       burst,
		ttl:         ttl,
		lastCleanup: time.Now(),
	}
}

// allow takes one token for key. When there is none it returns the number of
// seconds until the next one.
func (l *ipRateLimiter) allow(ip string) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	if now.Sub(l.lastCleanup) >= l.ttl {
		for key, v := range l.visitors {
			if now.Sub(v.lastSeen) > l.ttl {
				delete(l.visitors, key)
			}
		}
		l.lastCleanup = now
	}

	v, ok := l.visitors[ip]
	if !ok {
		if len(l.visitors) >= maxVisitors {
			for key := range l.visitors {
				delete(l.visitors, key)
				break
			}
		}
		v = &visitor{
			limiter:  rate.NewLimiter(l.limit, l.burst),
			lastSeen: now,
		}
		l.visitors[ip] = v
	}
	v.lastSeen = now

	reservation := v.limiter.ReserveN(now, 1)
	if delay := reservation.DelayFrom(now); delay > 0 {
		reservation.CancelAt(now)
		return false, int(math.Ceil(delay.Seconds()))
	}
	return true, 0
}

func AuthRateLimit(perMinute int, burst int) gin.HandlerFunc {
	if perMinute <= 0 {
		perMinute = 30
	}
	if burst <= 0 {
		burst = 10
	}

	limiter := newIPRateLimiter(rate.Every(time.Minute/time.Duration(perMinute)), burst, 15*time.Minute)

	return func(c *gin.Context) {
		allowed, retryAfter := limiter.allow(c.ClientIP())
		if allowed {
			c.Next()
			return
		}

		rejectTooManyRequests(c, retryAfter)
	}
}

func ApiKeyRateLimit(perMinute int, burst int) gin.HandlerFunc {
	if perMinute <= 0 {
		perMinute = 60
	}
	if burst <= 0 {
		burst = 20
	}
	limiter := newIPRateLimiter(rate.Every(time.Minute/time.Duration(perMinute)), burst, 15*time.Minute)

	return func(c *gin.Context) {
		// Prefer per-key bucket if API key present, else the authenticated user
		key := c.GetHeader("X-API-Key")
		if key == "" {
			auth := c.GetHeader("Authorization")
			if strings.HasPrefix(auth, "ApiKey ") {
				key = strings.TrimSpace(strings.TrimPrefix(auth, "ApiKey "))
			} else if strings.HasPrefix(auth, "apikey ") {
				key = strings.TrimSpace(strings.TrimPrefix(auth, "apikey "))
			}
		}
		// Web and bot traffic reaches the API from one address each (the BFF
		// and ressist-bot), so an IP bucket was shared by every user.
		bucket := "ip:" + c.ClientIP()
		if userID, ok := AuthenticatedUserID(c); ok {
			bucket = "u:" + userID
		}
		if key != "" {
			// use prefix to group (avoid storing raw in map key hash)
			if len(key) > 12 {
				bucket = "apikey:" + key[:12]
			} else {
				bucket = "apikey:" + key
			}
		}
		allowed, retryAfter := limiter.allow(bucket)
		if allowed {
			c.Next()
			return
		}
		rejectTooManyRequests(c, retryAfter)
	}
}

// rejectTooManyRequests writes the shared 429 body. retryAfter > 0 adds a
// Retry-After header so well-behaved clients can back off instead of retrying
// immediately.
func rejectTooManyRequests(c *gin.Context, retryAfter int) {
	if retryAfter > 0 {
		c.Header("Retry-After", strconv.Itoa(retryAfter))
	}
	c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
		"error":               "too many requests",
		"retry_after_seconds": retryAfter,
		"request_id":          GetRequestID(c),
	})
}

// IPRateLimit is a cheap per-address limiter intended to run *before*
// credential verification. AuthRateLimit is the same thing under a
// purpose-specific name; this one exists so call sites can say what they mean.
//
// Note this keys on c.ClientIP(), whose trustworthiness depends on
// router.SetTrustedProxies. With trusted proxies unset, ClientIP() is the TCP
// peer and cannot be spoofed by a header.
func IPRateLimit(perMinute int, burst int) gin.HandlerFunc {
	if perMinute <= 0 {
		perMinute = 300
	}
	if burst <= 0 {
		burst = 120
	}
	limiter := newIPRateLimiter(rate.Every(time.Minute/time.Duration(perMinute)), burst, 15*time.Minute)

	return func(c *gin.Context) {
		allowed, retryAfter := limiter.allow(c.ClientIP())
		if allowed {
			c.Next()
			return
		}
		rejectTooManyRequests(c, retryAfter)
	}
}

// PrincipalRateLimit buckets by authenticated user id, falling back to IP when
// no principal is present.
//
// Per-IP buckets are the wrong unit for endpoints whose cost is per-user
// (LMS sync fans out to every enrolled course). Keying on the principal means
// rotating source addresses or spreading across replicas does not multiply the
// quota, and one user cannot exhaust another user's budget.
func PrincipalRateLimit(perMinute int, burst int) gin.HandlerFunc {
	if perMinute <= 0 {
		perMinute = 30
	}
	if burst <= 0 {
		burst = 10
	}
	limiter := newIPRateLimiter(rate.Every(time.Minute/time.Duration(perMinute)), burst, 15*time.Minute)

	return func(c *gin.Context) {
		bucket := "ip:" + c.ClientIP()
		if userID, ok := AuthenticatedUserID(c); ok && strings.TrimSpace(userID) != "" {
			bucket = "u:" + userID
		}
		allowed, retryAfter := limiter.allow(bucket)
		if allowed {
			c.Next()
			return
		}
		rejectTooManyRequests(c, retryAfter)
	}
}

// RefreshRateLimit buckets by the refresh token presented in the cookie or the
// X-Refresh-Token header. The web BFF refreshes for all its users from a few
// addresses, so the strict per-IP budget made them lock each other out. A
// request without either goes through withoutToken.
//
// Run a per-IP limiter first: a new made-up token always gets a new bucket.
func RefreshRateLimit(cookieName string, perMinute int, burst int, withoutToken gin.HandlerFunc) gin.HandlerFunc {
	if perMinute <= 0 {
		perMinute = 30
	}
	if burst <= 0 {
		burst = 10
	}
	limiter := newIPRateLimiter(rate.Every(time.Minute/time.Duration(perMinute)), burst, 15*time.Minute)

	return func(c *gin.Context) {
		token, _ := c.Cookie(cookieName)
		if token == "" {
			token = strings.TrimSpace(c.GetHeader("X-Refresh-Token"))
		}
		if token == "" {
			withoutToken(c)
			return
		}
		hash := sha256.Sum256([]byte(token))
		allowed, retryAfter := limiter.allow(string(hash[:]))
		if allowed {
			c.Next()
			return
		}
		rejectTooManyRequests(c, retryAfter)
	}
}

// ExceptBot skips limiter for calls that carry the valid bot token. ressist-bot
// serves every Telegram user from one address, so a per-IP budget meant for
// strangers would throttle the morning briefing.
func ExceptBot(botToken string, limiter gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if botTokenMatches(strings.TrimSpace(c.GetHeader("X-Bot-Token")), strings.TrimSpace(botToken)) {
			c.Next()
			return
		}
		limiter(c)
	}
}
