package query

import (
	"errors"
	"testing"

	"bashart/backend/capability/audit/api"
)

func TestRebind(t *testing.T) {
	sql := "SELECT * FROM t WHERE a = ? AND b = ? LIMIT ? OFFSET ?"
	if got := Rebind(sql, "postgres"); got != "SELECT * FROM t WHERE a = $1 AND b = $2 LIMIT $3 OFFSET $4" {
		t.Fatalf("postgres rebind = %q", got)
	}
	if got := Rebind(sql, "sqlite"); got != sql {
		t.Fatalf("sqlite rebind = %q", got)
	}
	if got := Rebind("SELECT '?' AS literal", "postgres"); got != "SELECT '$1' AS literal" {
		t.Fatalf("rebind = %q", got)
	}
}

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
