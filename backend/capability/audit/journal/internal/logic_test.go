package internal

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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
		{"long request id", func(e *api.Entry) { e.RequestID = strings.Repeat("r", 129) }, "request_id"},
		{"long trace id", func(e *api.Entry) { e.TraceID = strings.Repeat("t", 129) }, "trace_id"},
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

func TestAuditPrepare_RejectsLongRequestID(t *testing.T) {
	now := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	valid := api.Entry{ActorUserID: "admin-1", Action: "user.suspend", TargetType: "user"}
	for _, mutate := range []func(*api.Entry){
		func(e *api.Entry) { e.RequestID = strings.Repeat("r", 129) },
		func(e *api.Entry) { e.TraceID = strings.Repeat("t", 129) },
	} {
		entry := valid
		mutate(&entry)
		if _, err := Prepare(entry, now, "id-1", nil); !errors.Is(err, api.ErrInvalidEntry) {
			t.Fatalf("long correlation id accepted: %v", err)
		}
	}
	entry := valid
	entry.RequestID = strings.Repeat("r", 128)
	entry.TraceID = strings.Repeat("t", 128)
	got, err := Prepare(entry, now, "id-1", nil)
	if err != nil {
		t.Fatalf("128-character correlation id rejected: %v", err)
	}
	if len(got.RequestID) != 128 || len(got.TraceID) != 128 {
		t.Fatalf("correlation ids truncated unexpectedly: %d/%d", len(got.RequestID), len(got.TraceID))
	}
}

func TestAuditPrepare_TruncatesLongSummaryInsteadOfRejecting(t *testing.T) {
	now := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	long := strings.Repeat("s", 1500)
	entry, err := Prepare(api.Entry{
		ActorUserID: "admin-1",
		Action:      "user.suspend",
		TargetType:  "user",
		Summary:     long,
	}, now, "id-1", nil)
	if err != nil {
		t.Fatalf("long summary rejected: %v", err)
	}
	if utf8.RuneCountInString(entry.Summary) != 500 || !utf8.ValidString(entry.Summary) {
		t.Fatalf("summary runes = %d valid=%v", utf8.RuneCountInString(entry.Summary), utf8.ValidString(entry.Summary))
	}
}

func TestAuditSummary500RunesTruncate(t *testing.T) {
	now := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	entry, err := Prepare(api.Entry{
		ActorUserID: "admin-1",
		Action:      "user.suspend",
		TargetType:  "user",
		Summary:     strings.Repeat("汉", 600),
		Reason:      strings.Repeat("因", 600),
	}, now, "id-1", nil)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if got := utf8.RuneCountInString(entry.Summary); got != 500 {
		t.Fatalf("summary runes = %d, want 500", got)
	}
	if got := utf8.RuneCountInString(entry.Reason); got != 500 {
		t.Fatalf("reason runes = %d, want 500", got)
	}
	if !utf8.ValidString(entry.Summary) || !utf8.ValidString(entry.Reason) {
		t.Fatal("truncation split a multi-byte rune")
	}
	if entry.Summary != strings.Repeat("汉", 500) {
		t.Fatal("truncation changed the kept prefix")
	}
}

func TestAuditSummaryRedactsInlineToken(t *testing.T) {
	now := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	entry, err := Prepare(api.Entry{
		ActorUserID: "admin-1",
		Action:      "user.suspend",
		TargetType:  "user",
		Summary:     "replayed session_token=abc123 and Bearer xyz.def.ghi for user-1",
		Reason:      "operator saw password=hunter2 in the report",
	}, now, "id-1", nil)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	for _, secret := range []string{"abc123", "xyz.def.ghi", "hunter2"} {
		if strings.Contains(entry.Summary, secret) || strings.Contains(entry.Reason, secret) {
			t.Fatalf("secret %q survived redaction: summary=%q reason=%q", secret, entry.Summary, entry.Reason)
		}
	}
	if !strings.Contains(entry.Summary, "session_token=[REDACTED]") || !strings.Contains(entry.Summary, "Bearer [REDACTED]") {
		t.Fatalf("summary not in the documented redacted shape: %q", entry.Summary)
	}
	if !strings.Contains(entry.Summary, "user-1") {
		t.Fatalf("benign summary text lost: %q", entry.Summary)
	}
}

func TestAuditRedactsSessionToken(t *testing.T) {
	now := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	entry, err := Prepare(api.Entry{
		ActorUserID: "admin-1",
		Action:      "user.suspend",
		TargetType:  "user",
		Metadata: map[string]string{
			"session_token": "sess-secret",
			"api_key":       "ak-secret",
			"secret":        "s-secret",
			"password":      "pw-secret",
			"authorization": "Bearer zzz",
			"cookie":        "sid=1",
			"session_id":    "keep-this",
			"user_id":       "u-1",
		},
	}, now, "id-1", nil)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	for _, key := range []string{"session_token", "api_key", "secret", "password", "authorization", "cookie"} {
		if entry.Metadata[key] != "[REDACTED]" {
			t.Fatalf("%s = %q, want redacted", key, entry.Metadata[key])
		}
	}
	if entry.Metadata["session_id"] != "keep-this" || entry.Metadata["user_id"] != "u-1" {
		t.Fatalf("benign metadata lost: %v", entry.Metadata)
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

// TestPrepare_FallsBackRequestTraceIDToEntryID pins the journal fallback
// (ruling X4/DEBT-ADMIN-REQID-01): with no upstream request/trace id, the
// freshly minted entry id fills RequestID and TraceID, so every row stays
// traceable without a second id generator.
func TestPrepare_FallsBackRequestTraceIDToEntryID(t *testing.T) {
	now := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	got, err := Prepare(api.Entry{
		ActorUserID: "admin-1", Action: "x", TargetType: "user",
	}, now, "entry-id-9", nil)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if got.RequestID != "entry-id-9" {
		t.Fatalf("RequestID = %q, want the entry id", got.RequestID)
	}
	if got.TraceID != "entry-id-9" {
		t.Fatalf("TraceID = %q, want the RequestID (entry id)", got.TraceID)
	}

	// A caller-supplied trace id is kept; only the empty request id falls back.
	got, err = Prepare(api.Entry{
		ActorUserID: "admin-1", Action: "x", TargetType: "user", TraceID: "trace-keep",
	}, now, "entry-id-10", nil)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if got.RequestID != "entry-id-10" || got.TraceID != "trace-keep" {
		t.Fatalf("RequestID=%q TraceID=%q, want entry-id-10 / trace-keep", got.RequestID, got.TraceID)
	}
}

// TestPrepare_DoesNotRejectUnknownResultValue keeps the current vocabulary
// boundary: result is closed to ResultSuccess / ResultFailure at the write-site
// constant level, but Prepare does not add a second value-domain check. A
// value outside the vocabulary in metadata is preserved as-is (no new value
// is introduced here).
func TestPrepare_DoesNotRejectUnknownResultValue(t *testing.T) {
	now := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	got, err := Prepare(api.Entry{
		ActorUserID: "admin-1", Action: "x", TargetType: "user",
		Metadata: map[string]string{api.MetadataResult: "weird"},
	}, now, "entry-id-11", nil)
	if err != nil {
		t.Fatalf("prepare must not add a result vocabulary rejection: %v", err)
	}
	if got.Metadata[api.MetadataResult] != "weird" {
		t.Fatalf("metadata result = %v, want preserved", got.Metadata)
	}
}

func TestNormalizeFilter_TrimsMethodAndKeyword(t *testing.T) {
	got, err := NormalizeFilter(api.Filter{Method: "  POST  ", Keyword: "  alice  ", Limit: 10})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if got.Method != "POST" || got.Keyword != "alice" {
		t.Fatalf("Method=%q Keyword=%q, want trimmed", got.Method, got.Keyword)
	}
}
