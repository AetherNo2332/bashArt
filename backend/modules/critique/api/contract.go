// Package api is the narrow contract of modules/critique. Critique owns its
// reports, immutable report versions, input fingerprints and rubric versions.
// It never imports canvas internals: canvas Reads and asset facts arrive only
// through the CanvasReviewSource port, adapted in assembly.
package api

import (
	"context"
	"encoding/json"
	"time"
)

// Caller is the trusted subject, minted by the transport/assembly.
type Caller struct {
	UserID   string `json:"-"`
	TenantID string `json:"-"`
}

// ScopeRef is critique's own scope reference; it never reuses canvas node types.
type ScopeRef struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// SourceRef is the review target critique understands: its own scope,
// object identity, version and kind. It is opaque to critique.
type SourceRef struct {
	Scope    ScopeRef `json:"scope"`
	ObjectID string   `json:"object_id"`
	Version  string   `json:"version"`
	Kind     string   `json:"kind"`
}

// ReviewInput is one image/asset input participating in the review, pinned by
// content fingerprint and version. It carries no signed URL or credential.
type ReviewInput struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Version     string `json:"version"`
	Fingerprint string `json:"fingerprint"`
	ContentType string `json:"content_type,omitempty"`
}

// ReviewSnapshot is the frozen read of the reviewed target. Version, input
// fingerprints and rubric version gate report staleness.
type ReviewSnapshot struct {
	Source           SourceRef     `json:"source"`
	Inputs           []ReviewInput `json:"inputs"`
	InputFingerprint string        `json:"input_fingerprint"`
}

// CanvasReviewSource is the only read edge critique has into canvas/assets.
// The real adapter reads canvas.Read view and assets metadata in assembly;
// unit tests use the minimal fake in contracttest.
type CanvasReviewSource interface {
	ReviewSnapshot(ctx context.Context, caller Caller, source SourceRef) (ReviewSnapshot, error)
}

// Report statuses.
const (
	ReportCurrent    = "current"
	ReportSuperseded = "superseded"
)

// CritiqueReport is one immutable report version. Payload contains only the
// report/issues/suggestions, never original image bytes, URLs or credentials.
type CritiqueReport struct {
	ID               string          `json:"id"`
	OwnerUserID      string          `json:"owner_user_id"`
	Source           SourceRef       `json:"source"`
	Version          int             `json:"version"`
	InputFingerprint string          `json:"input_fingerprint"`
	RubricVersion    string          `json:"rubric_version"`
	Status           string          `json:"status"`
	Payload          json.RawMessage `json:"payload"`
	CreatedAt        time.Time       `json:"created_at"`
}

// RubricVersion is one immutable rubric payload.
type RubricVersion struct {
	Version   string          `json:"version"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt time.Time       `json:"created_at"`
}

// CritiqueStore is the only persistence contract for reports and rubrics.
// Writes append a new version; an existing version is never overwritten.
type CritiqueStore interface {
	AppendReportVersion(ctx context.Context, report CritiqueReport) (CritiqueReport, error)
	GetReport(ctx context.Context, caller Caller, reportID string) (CritiqueReport, error)
	ListReports(ctx context.Context, caller Caller, source SourceRef) ([]CritiqueReport, error)
	GetRubric(ctx context.Context, version string) (RubricVersion, error)
	PutRubric(ctx context.Context, rubric RubricVersion) error
}

// Stale reports whether an existing report no longer matches the current
// source version, input fingerprint or rubric version. A single change makes it
// stale; a new review creates a new version and preserves the old record.
func Stale(report CritiqueReport, current ReviewSnapshot, rubricVersion string) bool {
	return report.Source.Version != current.Source.Version ||
		report.InputFingerprint != current.InputFingerprint ||
		report.RubricVersion != rubricVersion
}
