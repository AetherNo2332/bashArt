package canvasruntime

import (
	"encoding/json"

	"yingce/backend/internal/canvas/contract"
	"yingce/backend/internal/repository"
)

// GenerationSettingsInput contains only the choices consumed by the persisted codec.
// Prepared tasks, credentials and runtime state never cross this boundary.
type GenerationSettingsInput struct {
	Mode, Prompt, ChannelID, ChannelModelKey, LogicalModelID string
	Size, Quality, ImageResolution                           string
	Duration                                                 int
	VideoGenerateAudio                                       *bool
	ReferenceNodeIDs, ReferenceTransientIDs                  []string
	SourceNodeID                                             string
	ResolvedBindings                                         []contract.ReferenceBinding
}

type MediaApprovalInput struct {
	Mode, Title, NodeID, Intent  string
	ReferenceNodeIDs             []string
	Duration                     int
	Size, Quality                string
	VideoGenerateAudio           *bool
	CurrentTitle, CurrentVersion string
	Consumers                    []string
}

// ReferenceAvailabilityHost supplies the authenticated media/character view.
// The repository is the caller's current transaction or immutable read scope.
type ReferenceAvailabilityHost interface {
	ReferenceAvailability(*repository.Repository, string, string, string, json.RawMessage) (json.RawMessage, error)
}

type AnchorObservationHost interface {
	OutputReference(*repository.Repository, string, json.RawMessage) (json.RawMessage, error)
	ReferenceObservation(json.RawMessage) bool
}

type DirectorCharacterHost interface {
	CharacterVersion(*repository.Repository, string, json.RawMessage) (string, error)
}

type ModeReferenceLimit struct {
	Mode                string
	Image, Video, Audio int
}
