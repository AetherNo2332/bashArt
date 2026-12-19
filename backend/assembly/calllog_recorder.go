package assembly

import (
	"context"
	"strings"
	"time"

	"bashart/backend/capability/channeladmin"
	"bashart/backend/capability/channeladmin/api"
)

// recordCallLog persists one upstream call outcome through the channeladmin
// call logger.
//
// Discipline:
// - Recording is best-effort observability: a logger/store failure must never
//   break the execution path, so every error is swallowed here.
// - There is no polling, retry loop or background goroutine: the entry is
//   written synchronously right after the upstream call returns (G8).
// - The entry carries metadata only; request/response bodies are never passed
//   in, and the logger redacts secrets / URL query strings before insert.
//
// The concrete module is injected directly (composition root rule); a nil
// module means the write axis was not wired and recording is skipped.
func recordCallLog(ctx context.Context, logger *channeladmin.Module, entry api.ApiCallLog) {
	if logger == nil {
		return
	}
	entry.Status = strings.TrimSpace(entry.Status)
	if entry.Status == "" {
		entry.Status = "unknown"
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	_ = logger.Log(ctx, entry)
}

// callLogStatus maps an upstream execution outcome to the persisted status.
// A nil error is a succeeded call; any transport / upstream error is failed.
func callLogStatus(err error) string {
	if err == nil {
		return "succeeded"
	}
	return "failed"
}

// callLogErrorSummary keeps a bounded, redacted error summary. The channeladmin
// logger applies the final redaction and length bound on insert.
func callLogErrorSummary(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
