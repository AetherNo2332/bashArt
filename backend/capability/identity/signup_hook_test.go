package identity

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/identity/api"
	auditmodel "bashart/backend/foundation/audit"
)

// recordingSignupHook records the user ids it was called for and returns the
// injected error, so the best-effort registration callback path can be observed
// without a real affiliate axis.
type recordingSignupHook struct {
	err   error
	calls []string
}

func (h *recordingSignupHook) OnRegistered(_ context.Context, userID string) error {
	h.calls = append(h.calls, userID)
	return h.err
}

// TestSignupHook_FailureRecordsAuditButDoesNotBlockRegistration pins the
// post-registration callback contract (ruling W1-identity): a hook failure
// never rolls back or refuses the committed registration, but the failure is
// still recorded in the audit ledger with the error in Entry.Reason and the
// account snapshot frozen at append time.
func TestSignupHook_FailureRecordsAuditButDoesNotBlockRegistration(t *testing.T) {
	ctx := context.Background()
	backend := newBackend()
	deps := backend.deps()
	hook := &recordingSignupHook{err: errors.New("bonus axis unavailable")}
	deps.SignupHook = hook
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}

	session, err := module.Register(ctx, "alice", "alice@example.com", "correct-horse", "Alice")
	if err != nil {
		t.Fatalf("registration must succeed despite the hook failure: %v", err)
	}
	if len(hook.calls) != 1 || hook.calls[0] != session.UserID {
		t.Fatalf("hook calls = %v, want [%s]", hook.calls, session.UserID)
	}

	var hookEntry *auditmodel.Entry
	for i := range backend.auditEntries {
		if backend.auditEntries[i].Action == api.ActionSignupHookFailure {
			hookEntry = &backend.auditEntries[i]
		}
	}
	if hookEntry == nil {
		t.Fatalf("no signup-hook failure entry recorded; entries = %+v", backend.auditEntries)
	}
	if hookEntry.Reason != "bonus axis unavailable" {
		t.Fatalf("entry Reason = %q, want hook error", hookEntry.Reason)
	}
	if hookEntry.Metadata[auditmodel.MetadataResult] != auditmodel.ResultFailure {
		t.Fatalf("entry result = %q, want failure", hookEntry.Metadata[auditmodel.MetadataResult])
	}
	if _, leaked := hookEntry.Metadata["reason"]; leaked {
		t.Fatalf("failure reason must live in Entry.Reason, not metadata: %v", hookEntry.Metadata)
	}
	if hookEntry.TargetID != session.UserID {
		t.Fatalf("entry target = %q, want %q", hookEntry.TargetID, session.UserID)
	}
	if hookEntry.SnapshotUsername != "alice" || hookEntry.SnapshotDisplayName != "Alice" ||
		hookEntry.SnapshotAccount != "alice@example.com" {
		t.Fatalf("entry snapshot = username %q display %q account %q",
			hookEntry.SnapshotUsername, hookEntry.SnapshotDisplayName, hookEntry.SnapshotAccount)
	}
}

// TestSignupHook_NilHookIsSilent confirms an unset hook records no extra event.
func TestSignupHook_NilHookIsSilent(t *testing.T) {
	ctx := context.Background()
	module, backend := newModuleForTest(t)
	if _, err := module.Register(ctx, "bob", "bob@example.com", "correct-horse", "Bob"); err != nil {
		t.Fatalf("register: %v", err)
	}
	for _, entry := range backend.auditEntries {
		if entry.Action == api.ActionSignupHookFailure {
			t.Fatalf("nil hook recorded a failure entry: %+v", entry)
		}
	}
}
