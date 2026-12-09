// Package storyboard adapts Agent storyboard tools to canvas rules and durable
// operations. The host supplies policies owned by other capabilities.
package storyboard

import (
	"fmt"

	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/references"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

// Call carries only the identity and payload used by storyboard operations.
// MutationID is rebuilt by the host from durable execution context.
type Call struct {
	ID         string
	Name       string
	Arguments  string
	MutationID string
}

func (c Call) StoryboardCall() Call { return c }

type CallSource interface {
	StoryboardCall() Call
}

// MutationInput carries the exact before/after revision anchors for undo.
type MutationInput struct {
	UserID         string
	CanvasID       string
	StepID         string
	Operation      string
	BeforeRevision int64
	AfterRevision  int64
	BeforeJSON     string
	Preview        *agentadapter.MutationPreview
}

// Recorder must use the supplied transaction repository, including on retries.
type Recorder interface {
	RecordStoryboard(*repository.Repository, MutationInput) error
}

// Host keeps authorization-aware saves, character resolution and runtime error
// identity in their existing owners. Every repository callback receives the
// current read/write transaction. ReferenceResolver creates a per-read cache.
type Host struct {
	CanvasHash                 func(map[string]any) string
	CanvasContent              func(map[string]any) map[string]any
	FieldError                 func(field, issue, message string) error
	ArgumentError              func(error) error
	JSONArgumentError          func(error) error
	SnapshotConflict           func(string) error
	ValidateReferenceMigration func(map[string]any) error
	SaveDocument               func(*repository.Repository, *model.CanvasProject, map[string]any, platform.RuntimePolicySetting) error
	CreateNode                 func(map[string]any, CreateArgs, []any) map[string]any
	ReferenceResolver          func(*repository.Repository, string, string, map[string]any) func(references.Scope) map[string]any
	CharacterVersion           func(*repository.Repository, string, map[string]any) (map[string]any, error)
	FullState                  func(map[string]any, int) map[string]any
	ComposeVideo               func(map[string]any, map[string]any, []map[string]any, string) string
}

type Adapter struct {
	host Host
}

func New(host Host) (*Adapter, error) {
	required := map[string]bool{
		"CanvasHash":                 host.CanvasHash != nil,
		"CanvasContent":              host.CanvasContent != nil,
		"FieldError":                 host.FieldError != nil,
		"ArgumentError":              host.ArgumentError != nil,
		"JSONArgumentError":          host.JSONArgumentError != nil,
		"SnapshotConflict":           host.SnapshotConflict != nil,
		"ValidateReferenceMigration": host.ValidateReferenceMigration != nil,
		"SaveDocument":               host.SaveDocument != nil,
		"CreateNode":                 host.CreateNode != nil,
		"ReferenceResolver":          host.ReferenceResolver != nil,
		"CharacterVersion":           host.CharacterVersion != nil,
		"FullState":                  host.FullState != nil,
		"ComposeVideo":               host.ComposeVideo != nil,
	}
	for name, supplied := range required {
		if !supplied {
			return nil, fmt.Errorf("storyboard adapter requires %s", name)
		}
	}
	return &Adapter{host: host}, nil
}
