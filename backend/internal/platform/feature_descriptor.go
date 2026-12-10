package platform

import (
	"errors"
	"fmt"

	"yingce/backend/internal/kernel"
)

type FeatureKind string

const (
	FeatureVisibility FeatureKind = "visibility"
	FeatureCapability FeatureKind = "capability"
)

type FeatureEnforcement string

const (
	EnforcementUIVisible   FeatureEnforcement = "ui_visible"
	EnforcementServerTrim  FeatureEnforcement = "server_trim"
	EnforcementServerGuard FeatureEnforcement = "server_guard"
)

// FeatureDescriptor is the single source of truth for a feature key's gating
// semantics. Visibility only hides UI; capability must be enforced by a
// backend guard.
type FeatureDescriptor struct {
	Key           string             `json:"key"`
	Kind          FeatureKind        `json:"kind"`
	Default       bool               `json:"defaultEnabled"`
	Enforcement   FeatureEnforcement `json:"enforcement"`
	GuardKey      string             `json:"guardKey,omitempty"`
	Owner         string             `json:"owner,omitempty"`
	Consumer      string             `json:"consumer,omitempty"`
	DeniedMessage string             `json:"-"`
	get           func(FeatureAvailability) bool
	set           func(*FeatureAvailability, bool)
}

// FeatureCatalogEntry is the public catalog DTO consumed by the web feature
// gate. It carries the row revision so the admin surface can send
// expectedRevision on writes.
type FeatureCatalogEntry struct {
	Key            string             `json:"key"`
	Kind           FeatureKind        `json:"kind"`
	DefaultEnabled bool               `json:"defaultEnabled"`
	Enforcement    FeatureEnforcement `json:"enforcement"`
	Enabled        bool               `json:"enabled"`
	Revision       int64              `json:"revision"`
}

var (
	ErrUnknownFeature  = errors.New("unknown feature")
	ErrFeatureDisabled = errors.New("feature disabled")
)

type featureDefinition struct {
	FeatureDescriptor
}

// featureRegistry is the only place feature keys and their defaults live.
// Adding a flag requires a descriptor plus a backend guard (capability) or a
// declared trim consumer (visibility server_trim).
var featureRegistry = []featureDefinition{
	{
		FeatureDescriptor: FeatureDescriptor{
			Key: FeatureShortDrama, Kind: FeatureCapability, Default: true,
			Enforcement: EnforcementServerGuard, GuardKey: FeatureShortDrama, Owner: "platform",
			DeniedMessage: "短剧创作暂未开放",
			get:           func(v FeatureAvailability) bool { return v.ShortDramaEnabled },
			set:           func(v *FeatureAvailability, enabled bool) { v.ShortDramaEnabled = enabled },
		},
	},
	{
		FeatureDescriptor: FeatureDescriptor{
			Key: FeatureShortplay, Kind: FeatureCapability, Default: true,
			Enforcement: EnforcementServerGuard, GuardKey: FeatureShortplay, Owner: "platform",
			DeniedMessage: "短剧工作台暂未开放",
			get:           func(v FeatureAvailability) bool { return v.ShortplayEnabled },
			set:           func(v *FeatureAvailability, enabled bool) { v.ShortplayEnabled = enabled },
		},
	},
	{
		FeatureDescriptor: FeatureDescriptor{
			Key: FeatureTaskCenter, Kind: FeatureVisibility, Default: true,
			Enforcement: EnforcementUIVisible, Owner: "platform",
			DeniedMessage: "任务中心暂未开放",
			get:           func(v FeatureAvailability) bool { return v.TaskCenterEnabled },
			set:           func(v *FeatureAvailability, enabled bool) { v.TaskCenterEnabled = enabled },
		},
	},
	{
		FeatureDescriptor: FeatureDescriptor{
			Key: FeatureCredits, Kind: FeatureCapability, Default: true,
			Enforcement: EnforcementServerGuard, GuardKey: FeatureCredits, Owner: "platform",
			DeniedMessage: "积分功能暂未开放",
			get:           func(v FeatureAvailability) bool { return v.CreditsEnabled },
			set:           func(v *FeatureAvailability, enabled bool) { v.CreditsEnabled = enabled },
		},
	},
	{
		FeatureDescriptor: FeatureDescriptor{
			Key: FeatureCustomChannels, Kind: FeatureCapability, Default: true,
			Enforcement: EnforcementServerGuard, GuardKey: FeatureCustomChannels, Owner: "platform",
			DeniedMessage: "自定义渠道暂未开放",
			get:           func(v FeatureAvailability) bool { return v.CustomChannelsEnabled },
			set:           func(v *FeatureAvailability, enabled bool) { v.CustomChannelsEnabled = enabled },
		},
	},
	{
		FeatureDescriptor: FeatureDescriptor{
			Key: FeatureFrontendModels, Kind: FeatureCapability, Default: false,
			Enforcement: EnforcementServerGuard, GuardKey: FeatureFrontendModels, Owner: "platform",
			DeniedMessage: "前台模型目录暂未开放",
			get:           func(v FeatureAvailability) bool { return v.FrontendModelsEnabled },
			set:           func(v *FeatureAvailability, enabled bool) { v.FrontendModelsEnabled = enabled },
		},
	},
	{
		FeatureDescriptor: FeatureDescriptor{
			Key: FeaturePluginCenter, Kind: FeatureCapability, Default: true,
			Enforcement: EnforcementServerGuard, GuardKey: FeaturePluginCenter, Owner: "platform",
			DeniedMessage: "插件中心暂未开放",
			get:           func(v FeatureAvailability) bool { return v.PluginCenterEnabled },
			set:           func(v *FeatureAvailability, enabled bool) { v.PluginCenterEnabled = enabled },
		},
	},
	{
		FeatureDescriptor: FeatureDescriptor{
			Key: FeatureSystemPlugins, Kind: FeatureVisibility, Default: true,
			Enforcement: EnforcementServerTrim, Owner: "platform", Consumer: "app/protocol_registry.go",
			DeniedMessage: "系统插件暂未向普通用户展示",
			get:           func(v FeatureAvailability) bool { return v.SystemPluginsVisibleToUsers },
			set:           func(v *FeatureAvailability, enabled bool) { v.SystemPluginsVisibleToUsers = enabled },
		},
	},
	{
		FeatureDescriptor: FeatureDescriptor{
			Key: FeatureInspirationSources, Kind: FeatureVisibility, Default: true,
			Enforcement: EnforcementServerTrim, Owner: "platform", Consumer: "inspirations.Feed",
			DeniedMessage: "素材来源说明暂未开放",
			get:           func(v FeatureAvailability) bool { return v.InspirationSourcesVisible },
			set:           func(v *FeatureAvailability, enabled bool) { v.InspirationSourcesVisible = enabled },
		},
	},
	{
		FeatureDescriptor: FeatureDescriptor{
			Key: FeatureTimelineTranscription, Kind: FeatureCapability, Default: true,
			Enforcement: EnforcementServerGuard, GuardKey: FeatureTimelineTranscription, Owner: "platform",
			DeniedMessage: "字幕转写暂未开放",
			get:           func(v FeatureAvailability) bool { return v.TimelineTranscriptionEnabled },
			set:           func(v *FeatureAvailability, enabled bool) { v.TimelineTranscriptionEnabled = enabled },
		},
	},
	{
		FeatureDescriptor: FeatureDescriptor{
			Key: FeatureImageWorkbench, Kind: FeatureCapability, Default: false,
			Enforcement: EnforcementServerGuard, GuardKey: FeatureImageWorkbench, Owner: "platform",
			DeniedMessage: "生图暂未开放",
			get:           func(v FeatureAvailability) bool { return v.ImageWorkbenchEnabled },
			set:           func(v *FeatureAvailability, enabled bool) { v.ImageWorkbenchEnabled = enabled },
		},
	},
	{
		FeatureDescriptor: FeatureDescriptor{
			Key: FeatureVideoWorkbench, Kind: FeatureCapability, Default: false,
			Enforcement: EnforcementServerGuard, GuardKey: FeatureVideoWorkbench, Owner: "platform",
			DeniedMessage: "视频暂未开放",
			get:           func(v FeatureAvailability) bool { return v.VideoWorkbenchEnabled },
			set:           func(v *FeatureAvailability, enabled bool) { v.VideoWorkbenchEnabled = enabled },
		},
	},
	{
		FeatureDescriptor: FeatureDescriptor{
			Key: FeatureEcommerce, Kind: FeatureCapability, Default: false,
			Enforcement: EnforcementServerGuard, GuardKey: FeatureEcommerce, Owner: "platform",
			DeniedMessage: "电商创作暂未开放",
			get:           func(v FeatureAvailability) bool { return v.EcommerceEnabled },
			set:           func(v *FeatureAvailability, enabled bool) { v.EcommerceEnabled = enabled },
		},
	},
	{
		FeatureDescriptor: FeatureDescriptor{
			Key: FeatureEcommerceVideo, Kind: FeatureCapability, Default: false,
			Enforcement: EnforcementServerGuard, GuardKey: FeatureEcommerceVideo, Owner: "platform",
			DeniedMessage: "电商视频暂未开放",
			get:           func(v FeatureAvailability) bool { return v.EcommerceVideoEnabled },
			set:           func(v *FeatureAvailability, enabled bool) { v.EcommerceVideoEnabled = enabled },
		},
	},
}

var featureIndex = func() map[string]featureDefinition {
	index := make(map[string]featureDefinition, len(featureRegistry))
	for _, definition := range featureRegistry {
		index[definition.Key] = definition
	}
	return index
}()

// FeatureDescriptors returns a copy of the registered descriptors.
func FeatureDescriptors() []FeatureDescriptor {
	out := make([]FeatureDescriptor, 0, len(featureRegistry))
	for _, definition := range featureRegistry {
		out = append(out, definition.FeatureDescriptor)
	}
	return out
}

func featureDefinitionFor(key string) (featureDefinition, bool) {
	definition, ok := featureIndex[key]
	return definition, ok
}

func featureCatalog(value FeatureAvailability, revision int64) []FeatureCatalogEntry {
	out := make([]FeatureCatalogEntry, 0, len(featureRegistry))
	for _, definition := range featureRegistry {
		out = append(out, FeatureCatalogEntry{
			Key:            definition.Key,
			Kind:           definition.Kind,
			DefaultEnabled: definition.Default,
			Enforcement:    definition.Enforcement,
			Enabled:        definition.get(value),
			Revision:       revision,
		})
	}
	return out
}

// validateFeatureRegistry fails startup wiring when a capability has no
// backend guard or a server-trimmed visibility flag has no declared consumer.
func validateFeatureRegistry() error {
	seen := map[string]bool{}
	for _, definition := range featureRegistry {
		if definition.Key == "" {
			return errors.New("feature descriptor has an empty key")
		}
		if seen[definition.Key] {
			return fmt.Errorf("duplicate feature descriptor %q", definition.Key)
		}
		seen[definition.Key] = true
		if definition.get == nil || definition.set == nil {
			return fmt.Errorf("feature %q is missing its accessor", definition.Key)
		}
		switch definition.Kind {
		case FeatureCapability:
			if definition.Enforcement != EnforcementServerGuard || definition.GuardKey == "" {
				return fmt.Errorf("capability feature %q requires a server guard", definition.Key)
			}
		case FeatureVisibility:
			if definition.Enforcement == EnforcementServerGuard {
				return fmt.Errorf("visibility feature %q must not use server_guard", definition.Key)
			}
			if definition.Enforcement == EnforcementServerTrim && definition.Consumer == "" {
				return fmt.Errorf("visibility feature %q requires a declared trim consumer", definition.Key)
			}
		default:
			return fmt.Errorf("feature %q has an invalid kind %q", definition.Key, definition.Kind)
		}
	}
	return nil
}

func unknownFeatureError(feature string) error {
	return &kernel.AppError{
		Status: 400, Code: 400, Reason: kernel.ReasonFeatureUnknown,
		Message: "未知功能开放配置", Cause: ErrUnknownFeature,
		Details: map[string]any{"feature": feature},
	}
}

func featureDisabledError(definition featureDefinition) error {
	return &kernel.AppError{
		Status: 403, Code: 403, Reason: kernel.ReasonFeatureDisabled,
		Message: definition.DeniedMessage, Cause: ErrFeatureDisabled,
		Details: map[string]any{"feature": definition.Key},
	}
}
