package internal

import (
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/audit/api"
)

func TestPrepare_RequiresIdentityFields(t *testing.T) {
	now := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	valid := api.Entry{ActorUserID: "admin-1", Action: "user.suspend", TargetType: "user"}
	cases := []struct {
		name  string
		mut   func(*api.Entry)
		match string
	}{
		{"missing actor", func(e *api.Entry) { e.ActorUserID = "  " }, "actor_user_id"},
		{"missing action", func(e *api.Entry) { e.Action = "" }, "action is required"},
		{"missing target type", func(e *api.Entry) { e.TargetType = "" }, "target_type"},
		{"long action", func(e *api.Entry) { e.Action = strings.Repeat("a", 129) }, "128"},
		{"long summary", func(e *api.Entry) { e.Summary = strings.Repeat("s", 513) }, "512"},
	}
	for _, tc := range cases {
		entry := valid
		tc.mut(&entry)
		_, err := Prepare(entry, now, "id-1", nil)
		if !errors.Is(err, api.ErrInvalidEntry) || !strings.Contains(err.Error(), tc.match) {
			t.Errorf("%s: err = %v", tc.name, err)
		}
	}
	if _, err := Prepare(valid, now, "", nil); !errors.Is(err, api.ErrInvalidEntry) {
		t.Fatalf("empty id accepted: %v", err)
	}
}

func TestPrepare_FillsIdentityAndTimestamp(t *testing.T) {
	now := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	entry, err := Prepare(api.Entry{
		ActorUserID: " admin-1 ",
		Action:      " user.suspend ",
		TargetType:  "user",
		Metadata:    map[string]string{"session_token": "leak", "request_id": "r1"},
	}, now, "id-7", nil)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if entry.ID != "id-7" || !entry.CreatedAt.Equal(now) {
		t.Fatalf("identity not filled: %+v", entry)
	}
	if entry.ActorUserID != "admin-1" || entry.Action != "user.suspend" {
		t.Fatalf("not trimmed: %+v", entry)
	}
	if entry.Metadata["session_token"] != "[REDACTED]" {
		t.Fatalf("token leaked: %v", entry.Metadata)
	}
	if entry.Metadata["request_id"] != "r1" {
		t.Fatalf("benign metadata lost: %v", entry.Metadata)
	}
}

func TestPrepare_UsesInjectedRedactorWhenPresent(t *testing.T) {
	now := time.Now()
	entry, err := Prepare(api.Entry{ActorUserID: "a", Action: "x", TargetType: "user",
		Metadata: map[string]string{"k": "v"}}, now, "id", func(in map[string]string) map[string]string {
		return map[string]string{"only": "injected"}
	})
	if err != nil {
		t.Fatal(err)
	}
	if entry.Metadata["only"] != "injected" {
		t.Fatalf("injected redactor ignored: %v", entry.Metadata)
	}
}

func TestNormalizeFilter(t *testing.T) {
	cases := []struct {
		name  string
		in    api.Filter
		want  int
		error error
	}{
		{"defaults", api.Filter{}, api.DefaultPageLimit, nil},
		{"explicit", api.Filter{Limit: 10}, 10, nil},
		{"max", api.Filter{Limit: api.MaxPageLimit}, api.MaxPageLimit, nil},
		{"over max", api.Filter{Limit: api.MaxPageLimit + 1}, 0, api.ErrLimitOutOfRange},
		{"negative", api.Filter{Limit: -1}, 0, api.ErrLimitOutOfRange},
		{"negative offset", api.Filter{Offset: -1}, 0, api.ErrLimitOutOfRange},
	}
	for _, tc := range cases {
		got, err := NormalizeFilter(tc.in)
		if tc.error != nil {
			if !errors.Is(err, tc.error) {
				t.Errorf("%s: err = %v", tc.name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if got.Limit != tc.want {
			t.Errorf("%s: limit = %d, want %d", tc.name, got.Limit, tc.want)
		}
	}
}

func TestStoreError_IsClassified(t *testing.T) {
	if StoreError(nil) != nil {
		t.Fatal("nil must stay nil")
	}
	err := StoreError(errors.New("connection reset"))
	if !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("err = %v", err)
	}
	already := api.ErrStoreUnavailable
	if got := StoreError(already); !errors.Is(got, already) || got != already {
		t.Fatalf("already-classified error re-wrapped: %v", got)
	}
}
