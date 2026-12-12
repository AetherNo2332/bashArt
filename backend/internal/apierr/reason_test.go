package apierr

import "testing"

func TestReasonRegistry(t *testing.T) {
	for _, surface := range []Surface{SurfaceHTTP, SurfaceCanvas, SurfaceAgent} {
		if len(registries[surface]) == 0 {
			t.Fatalf("surface %q has no reasons", surface)
		}
	}
	if err := Validate(SurfaceHTTP, "rate_limited"); err != nil {
		t.Fatal(err)
	}
	if err := Validate(SurfaceCanvas, "canvas_events_epoch_required"); err != nil {
		t.Fatal(err)
	}
	if err := Validate(SurfaceAgent, "agent_scope_invalid"); err != nil {
		t.Fatal(err)
	}
	if err := Validate(SurfaceAgent, "rate_limited"); err == nil {
		t.Fatal("http reason accepted on agent surface without registration")
	}
	if err := Validate(SurfaceHTTP, ""); err == nil {
		t.Fatal("empty reason accepted")
	}
}

func TestReasonSnapshotIsStableAndCopied(t *testing.T) {
	first := Snapshot()
	second := Snapshot()
	if len(first) == 0 || len(first) != len(second) {
		t.Fatalf("snapshot sizes = %d/%d", len(first), len(second))
	}
	for i := range first {
		if first[i].Surface != second[i].Surface || first[i].Value != second[i].Value {
			t.Fatalf("snapshot order changed at %d: %+v vs %+v", i, first[i], second[i])
		}
	}
	first[0].SharedWith = append(first[0].SharedWith, SurfaceAgent)
	if len(Snapshot()[0].SharedWith) != len(second[0].SharedWith) {
		t.Fatal("snapshot exposed mutable registry state")
	}
}

func TestReasonOpenAPISubset(t *testing.T) {
	for _, value := range []string{
		"invalid_argument", "rate_limited", "quota_exceeded",
		"model_capability_not_supported", "provider_request_failed",
		"feature_unknown", "feature_disabled",
	} {
		spec, ok := Lookup(SurfaceHTTP, value)
		if !ok || !spec.OpenAPI {
			t.Fatalf("http reason %q missing from openapi subset", value)
		}
	}
}

// TestHTTPReasonsCoverKernelFeatureErrors guards the platform feature gate
// contract: RequireFeature returns kernel.AppError with these reasons, so the
// HTTP surface must register them or clients lose the machine-readable key.
func TestHTTPReasonsCoverKernelFeatureErrors(t *testing.T) {
	for _, value := range []string{"feature_unknown", "feature_disabled"} {
		if err := Validate(SurfaceHTTP, value); err != nil {
			t.Errorf("feature reason %q: %v", value, err)
		}
	}
}

func TestReasonRegistryHasNoRegistrationErrors(t *testing.T) {
	for _, err := range RegistrationErrors() {
		t.Error(err)
	}
}

func TestReasonSharingIsSymmetric(t *testing.T) {
	for _, err := range ValidateSharing() {
		t.Error(err)
	}
}

func TestCanvasReasonsCoverCommandLiterals(t *testing.T) {
	// 显式清单对应 canvas/commands 当前跨 HTTP/工具边界的 reason 字面量。
	for _, value := range []string{
		"invalid_argument", "invalid_operation", "invalid_connection", "invalid_reference",
		"permission_denied", "entity_deleted", "entity_version_conflict", "revision_conflict",
		"history_conflict", "history_empty", "operation_id_reused", "receipt_missing",
		"invalid_receipt", "invalid_document", "document_epoch_mismatch", "protocol_mismatch",
		"resource_not_owned", "reference_busy", "media_version_managed",
		"canvas_events_epoch_required", "canvas_edit_lease_conflict", "canvas_concurrent_write",
		"canvas_field_conflict", "canvas_object_missing", "canvas_media_assets_pending",
		"canvas_mutation_id_reused", "canvas_document_format_conflict", "canvas_invalid_base",
		"canvas_history_resources_missing", "reference_migration_required",
		"reference_migration_not_required", "reference_migration_conflict",
	} {
		if err := Validate(SurfaceCanvas, value); err != nil {
			t.Errorf("canvas reason %q: %v", value, err)
		}
	}
}

func TestAgentReasonsCoverKernelAndEventLiterals(t *testing.T) {
	for _, value := range []string{
		"agent_lease_lost", "agent_skill_budget_exceeded", "agent_skill_defaults_revision_conflict",
		"agent_skill_defaults_invalid", "agent_workspace_revision_conflict", "agent_undo_conflict",
		"agent_run_finished", "agent_approval_not_permitted", "agent_interjection_run_finished",
		"agent_interjection_already_delivered", "agent_run_state_busy", "agent_scope_invalid",
		"agent_conversation_stale_parent", "agent_protocol_mismatch", "director_preview_not_found",
		"director_viewport_unavailable", "model_step_timeout", "model_request_timeout",
		"model_connection_reset", "model_connection_refused", "model_stream_stalled",
		"model_task_failed", "truncated_output", "tool_retry_exhausted", "completion_blocked",
	} {
		if err := Validate(SurfaceAgent, value); err != nil {
			t.Errorf("agent reason %q: %v", value, err)
		}
	}
}

func TestHTTPReasonsCoverPlatformErrorCodes(t *testing.T) {
	// failPlatform 把平台错误投影到 HTTP 信封，reason 保持平台字面量，必须登记在 http surface。
	for _, value := range []string{
		"invalid_request", "unauthorized", "forbidden", "not_found", "model_unavailable",
		"model_not_supported", "reference_unavailable", "insufficient_credits", "cost_limit_exceeded",
		"quote_expired", "idempotency_conflict", "active_task_limit", "action_not_allowed",
		"billing_pending_review", "media_delivery_failed", "unavailable", "internal",
	} {
		if err := Validate(SurfaceHTTP, value); err != nil {
			t.Errorf("platform reason %q: %v", value, err)
		}
	}
}
