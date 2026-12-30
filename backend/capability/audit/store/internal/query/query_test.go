package query

import (
	"errors"
	"strings"
	"testing"

	"bashart/backend/capability/audit/api"
	"bashart/backend/foundation/sqldb"
)

func TestWhere(t *testing.T) {
	clause, args := Where(api.Filter{})
	if clause != "" || args != nil {
		t.Fatalf("empty filter produced %q %v", clause, args)
	}
	clause, args = Where(api.Filter{ActorUserID: "a1", Action: "x", TargetType: "user", TargetID: "u9"})
	want := " WHERE actor_user_id = ? AND action = ? AND target_type = ? AND target_id = ?"
	if clause != want {
		t.Fatalf("clause = %q", clause)
	}
	if len(args) != 4 || args[0] != "a1" || args[3] != "u9" {
		t.Fatalf("args = %v", args)
	}
}

func TestWhere_MethodMetadataArm(t *testing.T) {
	clause, args := Where(api.Filter{Method: "POST"})
	if clause == "" {
		t.Fatal("method filter produced no clause")
	}
	if !strings.Contains(clause, "metadata_json LIKE ? ESCAPE '\\'") {
		t.Fatalf("method arm = %q, want a metadata_json LIKE arm", clause)
	}
	if len(args) != 1 || args[0] != `%"method":"POST"%` {
		t.Fatalf("method args = %v", args)
	}
}

func TestWhere_KeywordArm(t *testing.T) {
	clause, args := Where(api.Filter{Keyword: "ali"})
	if clause == "" {
		t.Fatal("keyword filter produced no clause")
	}
	for _, column := range []string{"snapshot_username", "snapshot_display_name", "snapshot_account", "summary"} {
		if !strings.Contains(clause, column+" LIKE ? ESCAPE '\\'") {
			t.Fatalf("keyword arm missing %s: %q", column, clause)
		}
	}
	if len(args) != 4 {
		t.Fatalf("keyword args = %v, want 4 bound values", args)
	}
	for _, arg := range args {
		if arg != `%ali%` {
			t.Fatalf("keyword arg = %q, want %%%s%%", arg, "ali")
		}
	}
}

func TestWhere_KeywordEscapesWildcards(t *testing.T) {
	clause, args := Where(api.Filter{Keyword: "100%"})
	if clause == "" {
		t.Fatal("keyword filter produced no clause")
	}
	for _, arg := range args {
		if !strings.Contains(arg.(string), `100\%`) {
			t.Fatalf("wildcard not escaped: %q", arg)
		}
	}
}

func TestWhere_MetadataKeysAreFrozenConstants(t *testing.T) {
	// Each metadata arm must reference the frozen key constant, not a second
	// string copy, and bind the encoded value under that key. The five arms
	// cover result / ip / user_agent / session_ref / method.
	cases := []struct {
		name   string
		filter api.Filter
		key    string
		value  string
	}{
		{"result", api.Filter{Result: api.ResultFailure}, api.MetadataResult, "failure"},
		{"ip", api.Filter{IP: "127.0.0.1"}, api.MetadataIP, "127.0.0.1"},
		{"user agent", api.Filter{UserAgent: "ua-1"}, api.MetadataUserAgent, "ua-1"},
		{"session ref", api.Filter{SessionRef: "sess-1"}, api.MetadataSessionRef, "sess-1"},
		{"method", api.Filter{Method: "POST"}, api.MetadataMethod, "POST"},
	}
	for _, tc := range cases {
		clause, args := Where(tc.filter)
		if clause == "" {
			t.Fatalf("%s: filter produced no clause", tc.name)
		}
		if !strings.Contains(clause, "metadata_json LIKE ? ESCAPE '\\'") {
			t.Fatalf("%s arm = %q, want a metadata_json LIKE arm", tc.name, clause)
		}
		wantArg := `%"` + sqldb.EscapeLike(tc.key) + `":"` + sqldb.EscapeLike(tc.value) + `"%`
		if len(args) != 1 || args[0] != wantArg {
			t.Fatalf("%s args = %v, want encoded %q", tc.name, args, wantArg)
		}
	}
}

func TestWhere_ReasonEqualityArm(t *testing.T) {
	clause, args := Where(api.Filter{Reason: "abuse report"})
	if clause != " WHERE reason = ?" {
		t.Fatalf("clause = %q", clause)
	}
	if len(args) != 1 || args[0] != "abuse report" {
		t.Fatalf("args = %v", args)
	}
}

func TestMetadataRoundTrip(t *testing.T) {
	raw, err := MetadataJSON(nil)
	if err != nil || raw != "{}" {
		t.Fatalf("nil metadata = %q, %v", raw, err)
	}
	raw, err = MetadataJSON(map[string]string{"b": "2", "a": "1"})
	if err != nil {
		t.Fatal(err)
	}
	if raw != `{"a":"1","b":"2"}` {
		t.Fatalf("not deterministic: %q", raw)
	}
	got, err := DecodeMetadata(raw)
	if err != nil || got["a"] != "1" {
		t.Fatalf("decode = %v, %v", got, err)
	}
	if none, err := DecodeMetadata("{}"); err != nil || none != nil {
		t.Fatalf("empty object = %v, %v", none, err)
	}
	for _, corrupt := range []string{"", "   ", "null", "[]", `"x"`, "{bad", `{"a":1}`, `{"a":"1"} trailing`} {
		if _, err := DecodeMetadata(corrupt); !errors.Is(err, ErrInvalidMetadata) {
			t.Fatalf("corrupt metadata %q = %v, want ErrInvalidMetadata", corrupt, err)
		}
	}
}

func TestWindow(t *testing.T) {
	cases := []struct {
		name          string
		limit, offset int
		wantLimit     int64
		wantOffset    int64
	}{
		{name: "zero means default", limit: 0, offset: 0, wantLimit: int64(api.DefaultPageLimit)},
		{name: "negative limit falls back to default", limit: -7, offset: 0, wantLimit: int64(api.DefaultPageLimit)},
		{name: "above the hard cap is clamped", limit: 1000, offset: 0, wantLimit: int64(api.MaxPageLimit)},
		{name: "inside the window is untouched", limit: 10, offset: 20, wantLimit: 10, wantOffset: 20},
		{name: "negative offset is zero", limit: 10, offset: -3, wantLimit: 10, wantOffset: 0},
	}
	for _, tc := range cases {
		limit, offset := Window(api.Filter{Limit: tc.limit, Offset: tc.offset})
		if limit != tc.wantLimit || offset != tc.wantOffset {
			t.Fatalf("%s: window = (%d, %d), want (%d, %d)", tc.name, limit, offset, tc.wantLimit, tc.wantOffset)
		}
	}
}
