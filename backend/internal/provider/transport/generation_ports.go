package transport

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
)

// PortraitReferenceValidator validates provider-owned portrait assets before a
// generation request leaves the composition root.
type PortraitReferenceValidator interface {
	ValidateArkPortraitReferences(userID string, input *generation.Input) error
}

// CapabilityValidator implements the generation capability port over the
// authoritative config resolver and the Ark portrait owner. It never reads
// repositories directly.
type CapabilityValidator struct {
	Resolver   *ConfigResolver
	References PortraitReferenceValidator
}

func (v CapabilityValidator) ValidateCapabilityAndAssets(_ context.Context, userID string, input *generation.Input, _ bool) error {
	if v.Resolver == nil || v.Resolver.Ready() != nil || input == nil {
		return generation.ErrExecutionUnavailable
	}
	if input.Mode == "image" {
		if err := v.Resolver.ValidateImageCapability(input); err != nil {
			return err
		}
	}
	if input.Mode == "video" {
		if err := v.Resolver.ValidateVideoCapability(input); err != nil {
			return err
		}
	}
	if v.References == nil {
		return generation.ErrExecutionUnavailable
	}
	return v.References.ValidateArkPortraitReferences(userID, input)
}

// MediaPreparation implements the generation media preparation port. Hydration
// stays in the transport package; provider-specific preparation and task
// validation remain caller-injected effects.
type MediaPreparation struct {
	Hydrator *MediaHydrator
	Prepare  func(context.Context, string, *generation.Input) error
	Validate func(*generation.Input) error
}

func (m MediaPreparation) HydrateAndPrepareMedia(ctx context.Context, userID string, input *generation.Input, policy generation.MediaHydrationPolicy) error {
	if m.Hydrator == nil || input == nil {
		return generation.ErrExecutionUnavailable
	}
	if err := m.Hydrator.Hydrate(userID, input, policy); err != nil {
		return err
	}
	if m.Prepare != nil {
		if err := m.Prepare(ctx, userID, input); err != nil {
			return err
		}
	}
	if input.Mode == "video" && input.VideoCapability != nil {
		if m.Validate == nil {
			return generation.ErrExecutionUnavailable
		}
		return m.Validate(input)
	}
	return nil
}

// ResolveConfigRaw decodes, resolves and re-encodes one provider config snapshot
// with the same number-preserving codec used by generation tasks.
func ResolveConfigRaw(raw json.RawMessage, resolve func(generation.Config) (generation.Config, error)) (json.RawMessage, error) {
	if resolve == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	var config generation.Config
	if err := logicalmodel.DecodeStateJSON(raw, &config); err != nil {
		return nil, err
	}
	config, err := resolve(config)
	if err != nil {
		return nil, err
	}
	return json.Marshal(config)
}

var (
	_ generation.MediaResolver       = (*MediaHydrator)(nil)
	_ generation.ConfigResolver      = (*ConfigResolver)(nil)
	_ generation.StyleProfileApplier = (*StyleApplication)(nil)
	_ generation.CapabilityValidator = CapabilityValidator{}
	_ generation.MediaPreparation    = MediaPreparation{}
)
