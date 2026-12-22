package sortutil

import "testing"

func TestParseAndOrderClause(t *testing.T) {
	tests := []struct{ in, parsed, clause string }{
		{"", DeadlineAsc, "deadline asc"},
		{"deadline_asc", DeadlineAsc, "deadline asc"},
		{" DEADLINE_DESC ", DeadlineDesc, "deadline desc"},
		{"newest", Newest, "created_at desc"},
		{"oldest", Oldest, "created_at asc"},
		{"deadline; DROP TABLE events", DeadlineAsc, "deadline asc"},
	}
	for _, tc := range tests {
		got := Parse(tc.in)
		if got != tc.parsed {
			t.Errorf("Parse(%q) = %q, want %q", tc.in, got, tc.parsed)
		}
		if clause := OrderClause(got); clause != tc.clause {
			t.Errorf("OrderClause(%q) = %q, want %q", got, clause, tc.clause)
		}
	}
	if got := OrderClause("1; DROP TABLE events"); got != "deadline asc" {
		t.Errorf("unknown sort must not reach SQL, got %q", got)
	}
}
