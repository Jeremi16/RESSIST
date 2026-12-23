// Package metrics holds the business metrics served at /metrics. Labels are
// fixed sets: a user id would create one time series per user.
package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// LMSSyncTotal counts provider syncs. result is "success", "partial" or a
	// models.SyncError code.
	LMSSyncTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "ressist_lms_sync_total",
		Help: "LMS syncs by provider and result.",
	}, []string{"provider", "result"})

	LMSSyncDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "ressist_lms_sync_duration_seconds",
		Help:    "Time to fetch and store one provider for one user.",
		Buckets: []float64{.25, .5, 1, 2.5, 5, 10, 20, 45, 90},
	}, []string{"provider"})

	LMSSyncLastRun = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "ressist_lms_sync_last_run_timestamp_seconds",
		Help: "Unix time at which the last scheduled sync run finished.",
	})

	LMSSyncBatchUsers = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "ressist_lms_sync_batch_users",
		Help: "Users handled by the last scheduled sync run.",
	})
)
