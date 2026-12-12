package transport

import (
	"context"

	"yingce/backend/internal/generation"
)

// ResolveConfig exposes the generation config port without duplicating the
// channel, model and media-transport resolution rules.
func (s *ConfigResolver) ResolveConfig(config generation.Config) (generation.Config, error) {
	return s.Resolve(config)
}

// HydrateGenerationMedia is the generation media port over the existing
// hydrator. URL preference stays the only caller-visible switch.
func (s *MediaHydrator) HydrateGenerationMedia(userID string, input *generation.Input, preferURL bool) error {
	return s.Hydrate(userID, input, generation.MediaHydrationPolicy{PreferURL: preferURL})
}

// ApplyStyleProfile is the generation style port over the existing projector.
func (s *StyleApplication) ApplyStyleProfile(userID string, projectID string, input *generation.Input) error {
	return s.Apply(userID, projectID, input)
}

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

var (
	_ generation.MediaResolver       = (*MediaHydrator)(nil)
	_ generation.ConfigResolver      = (*ConfigResolver)(nil)
	_ generation.StyleProfileApplier = (*StyleApplication)(nil)
	_ generation.CapabilityValidator = CapabilityValidator{}
	_ generation.MediaPreparation    = MediaPreparation{}
)
