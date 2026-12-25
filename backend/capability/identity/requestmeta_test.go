package identity

import (
	"context"
	"testing"

	"bashart/backend/capability/identity/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/requestmeta"
)

// findFailureEntry locates the audit event recorded by the recordEvent path
// for an authentication failure, or fails the test if none exists.
func findFailureEntry(t *testing.T, backend *memoryBackend) *auditmodel.Entry {
	t.Helper()
	for i := range backend.auditEntries {
		if backend.auditEntries[i].Action == api.ActionLoginFailure {
			return &backend.auditEntries[i]
		}
	}
	t.Fatalf("no login failure audit entry recorded; entries = %+v", backend.auditEntries)
	return nil
}

// TestRecordEvent_AttachesRequestMetaFromContext pins the identity recordEvent
// path: an authentication failure recorded under a context bound with
// requestmeta carries the inbound request/trace id onto the audit entry.
func TestRecordEvent_AttachesRequestMetaFromContext(t *testing.T) {
	module, backend := newModuleForTest(t)
	ctx := requestmeta.Bind(context.Background(), "req-id-1", "trace-id-1")

	_, _ = module.Login(ctx, "nobody", "wrong-password", api.RequestFingerprint{IP: "127.0.0.1"})

	entry := findFailureEntry(t, backend)
	if entry.RequestID != "req-id-1" || entry.TraceID != "trace-id-1" {
		t.Fatalf("correlation ids = %q / %q, want req-id-1 / trace-id-1", entry.RequestID, entry.TraceID)
	}
}

// TestRecordEvent_LeavesEmptyRequestMetaWithoutContext pins the missing-context
// semantic: an unbound ctx records empty correlation ids; the flow must not
// panic, mint an id, or fail the login over the missing metadata.
func TestRecordEvent_LeavesEmptyRequestMetaWithoutContext(t *testing.T) {
	module, backend := newModuleForTest(t)

	_, _ = module.Login(context.Background(), "nobody", "wrong-password", api.RequestFingerprint{})

	entry := findFailureEntry(t, backend)
	if entry.RequestID != "" || entry.TraceID != "" {
		t.Fatalf("correlation ids = %q / %q, want empty", entry.RequestID, entry.TraceID)
	}
}
