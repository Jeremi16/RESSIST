package moodle

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

type failing struct{}

func (failing) RoundTrip(*http.Request) (*http.Response, error) { return nil, errors.New("no route") }

func TestFetchErrorsNeverContainTheToken(t *testing.T) {
	c := NewWithHTTPClient(&http.Client{Transport: failing{}})
	for _, url := range []string{"https://moodle.test/x.ics?authtoken=SECRET", "file:///x?authtoken=SECRET", "https://moodle.test/%zz?authtoken=SECRET"} {
		if _, err := c.FetchMoodleCalendar(context.Background(), url); err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("err = %v", err)
		}
	}
}
