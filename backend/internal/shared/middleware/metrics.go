package middleware

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	metricsOnce sync.Once

	httpRequestsTotal *prometheus.CounterVec
	httpRequestLatMS  *prometheus.HistogramVec
)

func initMetrics() {
	metricsOnce.Do(func() {
		httpRequestsTotal = prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "ressist_http_requests_total",
				Help: "Total number of HTTP requests.",
			},
			[]string{"method", "path", "status"},
		)
		httpRequestLatMS = prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "ressist_http_request_latency_ms",
				Help:    "HTTP request latency in milliseconds.",
				Buckets: []float64{5, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000},
			},
			[]string{"method", "path", "status"},
		)

		prometheus.MustRegister(httpRequestsTotal, httpRequestLatMS)
	})
}

func HTTPMetrics() gin.HandlerFunc {
	initMetrics()

	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		// Only the route template is a bounded label value. When Gin cannot
		// match a route (404, redirect, middleware abort), c.FullPath() is ""
		// and the raw URL would put attacker-controlled text into the label
		// set — one new time series per unique path, forever. Collapse those
		// into a single bucket instead.
		path := c.FullPath()
		if path == "" {
			path = "unmatched"
		}

		// net/http accepts any token as a method, so it needs the same care.
		method := c.Request.Method
		switch method {
		case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
		default:
			method = "other"
		}

		statusCode := c.Writer.Status()
		status := strconv.Itoa(statusCode)

		httpRequestsTotal.WithLabelValues(method, path, status).Inc()
		httpRequestLatMS.WithLabelValues(method, path, status).Observe(float64(time.Since(start).Milliseconds()))
	}
}

func PrometheusHandler() gin.HandlerFunc {
	handler := promhttp.Handler()
	return gin.WrapH(handler)
}
