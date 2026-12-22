package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

func serve(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New(srv.URL, "tok")
}

func TestRequests(t *testing.T) {
	var got, reply string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = fmt.Sprintf("%s %s act=%s type=%s %s", r.Method, r.URL.RequestURI(), r.Header.Get("X-Act-As-User"), r.Header.Get("Content-Type"), body)
		if r.Header.Get("X-Bot-Token") != "tok" {
			t.Errorf("bot token missing on %s", r.URL)
		}
		_, _ = io.WriteString(w, reply)
	})
	for _, tc := range []struct {
		name, reply, want string
		call              func() error
	}{
		{"by telegram", `{}`, "GET /internal/users/by-telegram/a%2Fb act= type= ", func() error { _, err := c.GetUserByTelegram("a/b"); return err }},
		{"user", `{}`, "GET /internal/users/u1 act= type= ", func() error { _, err := c.GetUser("u1"); return err }},
		{"verify", `{}`, `POST /internal/telegram/verify act= type=application/json {"chat_id":"9","code":"C","telegram_username":"ani"}`,
			func() error { _, err := c.VerifyTelegram("C", "9", "ani"); return err }},
		{"verify without username", `{}`, `POST /internal/telegram/verify act= type=application/json {"chat_id":"9","code":"C"}`,
			func() error { _, err := c.VerifyTelegram("C", "9", ""); return err }},
		{"assignments", `[]`, "GET /v1/assignments act=u1 type= ", func() error { _, err := c.GetAssignments("u1"); return err }},
		{"complete", `{}`, `POST /v1/assignments/complete act=u1 type=application/json {"assignment_id":"a1"}`,
			func() error { return c.CompleteAssignment("u1", "a1") }},
		{"due", `[]`, "GET /internal/scheduler/due?hours_before=6&window_minutes=12 act= type= ",
			func() error { _, err := c.GetDueAssignments(6, 12); return err }},
		{"mark sent", `{}`, `POST /internal/scheduler/mark-sent act= type=application/json {"assignment_id":"a1","key":"6h"}`,
			func() error { return c.MarkReminderSent("a1", "6h") }},
	} {
		reply = tc.reply
		if err := tc.call(); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		if got != tc.want {
			t.Errorf("%s sent\n %s\nwant\n %s", tc.name, got, tc.want)
		}
	}
}

func TestNullListsBecomeEmpty(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "null") })
	if items, err := c.GetAssignments("u"); err != nil || items == nil {
		t.Errorf("assignments = %v, %v", items, err)
	}
	if rows, err := c.GetDueAssignments(1, 1); err != nil || rows == nil {
		t.Errorf("due = %v, %v", rows, err)
	}
}

func TestErrors(t *testing.T) {
	status, body := 409, `{"error":"x"}`
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	_, err := c.GetUser("u")
	if StatusOf(err) != 409 || !strings.Contains(err.Error(), "status 409") {
		t.Errorf("err = %v", err)
	}
	if StatusOf(fmt.Errorf("wrapped: %w", err)) != 409 {
		t.Error("a wrapped error must keep its status")
	}
	body = "x" + strings.Repeat("é", 400) // the cut falls inside a character
	if _, err = c.GetUser("u"); !utf8.ValidString(err.Error()) || len(err.Error()) > 400 {
		t.Errorf("long body: %d bytes, valid=%v", len(err.Error()), utf8.ValidString(err.Error()))
	}
	status, body = 200, "<html>"
	if _, err = c.GetUser("u"); err == nil || StatusOf(err) != 0 {
		t.Errorf("a non-JSON reply must be an error: %v", err)
	}
	if StatusOf(errors.New("x")) != 0 || StatusOf(nil) != 0 {
		t.Error("other errors have no status")
	}
	if _, err := New("http://127.0.0.1:1", "t").GetUser("u"); err == nil || StatusOf(err) != 0 {
		t.Errorf("unreachable API: %v", err)
	}
}

func TestBriefingCandidatesPagination(t *testing.T) {
	var queries []string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		after := r.URL.Query().Get("after_id")
		next := map[string]string{"": "a b", "a b": "c"}[after]
		_ = json.NewEncoder(w).Encode(map[string]any{"users": []map[string]string{{"id": after + "!"}}, "next_after": next})
	})
	users, err := c.GetBriefingCandidates()
	if err != nil || len(users) != 3 || users[2].ID != "c!" {
		t.Fatalf("users = %+v, err = %v", users, err)
	}
	if got := strings.Join(queries, " "); got != "limit=200 limit=200&after_id=a+b limit=200&after_id=c" {
		t.Errorf("queries = %s", got)
	}

	calls := 0
	c = serve(t, func(w http.ResponseWriter, _ *http.Request) {
		if calls++; calls == 2 {
			w.WriteHeader(500)
			return
		}
		_, _ = io.WriteString(w, `{"users":[{"id":"1"}],"next_after":"1"}`)
	})
	if _, err := c.GetBriefingCandidates(); err == nil {
		t.Error("a failing page must not look like the full roster")
	}
}

func TestAssignmentOpen(t *testing.T) {
	for _, tc := range []struct {
		a    Assignment
		want bool
	}{
		{Assignment{}, true},
		{Assignment{Status: "pending"}, true},
		{Assignment{Completed: true}, false},
		{Assignment{Status: "completed"}, false},
		{Assignment{Status: "missed"}, false},
	} {
		if got := tc.a.Open(); got != tc.want {
			t.Errorf("%+v = %v", tc.a, got)
		}
	}
}
