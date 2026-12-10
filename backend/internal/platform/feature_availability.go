package platform

import (
	"context"
	"encoding/json"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings"
)

const featureAvailabilitySettingKey = "feature_availability"

const (
	FeatureShortDrama            = "shortDrama"
	FeatureShortplay             = "shortplay"
	FeatureTaskCenter            = "taskCenter"
	FeatureCredits               = "credits"
	FeatureCustomChannels        = "customChannels"
	FeatureFrontendModels        = "frontendModels"
	FeaturePluginCenter          = "pluginCenter"
	FeatureSystemPlugins         = "systemPluginsVisibleToUsers"
	FeatureInspirationSources    = "inspirationSourcesVisible"
	FeatureTimelineTranscription = "timelineTranscription"
	FeatureImageWorkbench        = "imageWorkbench"
	FeatureVideoWorkbench        = "videoWorkbench"
	FeatureEcommerce             = "ecommerce"
	FeatureEcommerceVideo        = "ecommerceVideo"
)

type FeatureAvailability struct {
	WelcomeEnabled               bool `json:"welcomeEnabled"`
	ShortDramaEnabled            bool `json:"shortDramaEnabled"`
	ShortplayEnabled             bool `json:"shortplayEnabled"`
	TaskCenterEnabled            bool `json:"taskCenterEnabled"`
	CreditsEnabled               bool `json:"creditsEnabled"`
	CustomChannelsEnabled        bool `json:"customChannelsEnabled"`
	FrontendModelsEnabled        bool `json:"frontendModelsEnabled"`
	PluginCenterEnabled          bool `json:"pluginCenterEnabled"`
	SystemPluginsVisibleToUsers  bool `json:"systemPluginsVisibleToUsers"`
	InspirationSourcesVisible    bool `json:"inspirationSourcesVisible"`
	TimelineTranscriptionEnabled bool `json:"timelineTranscriptionEnabled"`
	ImageWorkbenchEnabled        bool `json:"imageWorkbenchEnabled"`
	VideoWorkbenchEnabled        bool `json:"videoWorkbenchEnabled"`
	EcommerceEnabled             bool `json:"ecommerceEnabled"`
	EcommerceVideoEnabled        bool `json:"ecommerceVideoEnabled"`
}

type PublicFeatureAvailability struct {
	FeatureAvailability
	Configured bool                  `json:"configured"`
	UpdatedBy  string                `json:"updatedBy,omitempty"`
	UpdatedAt  time.Time             `json:"updatedAt,omitempty"`
	Revision   int64                 `json:"revision"`
	Catalog    []FeatureCatalogEntry `json:"catalog"`
}

func DefaultFeatureAvailability() FeatureAvailability {
	// 缺少配置代表尚未由运维接管；前台模型需要明确配置后才开放。
	return FeatureAvailability{
		WelcomeEnabled:               true,
		ShortDramaEnabled:            true,
		ShortplayEnabled:             true,
		TaskCenterEnabled:            true,
		CreditsEnabled:               true,
		CustomChannelsEnabled:        true,
		FrontendModelsEnabled:        false,
		PluginCenterEnabled:          true,
		SystemPluginsVisibleToUsers:  true,
		InspirationSourcesVisible:    true,
		TimelineTranscriptionEnabled: true,
		ImageWorkbenchEnabled:        false,
		VideoWorkbenchEnabled:        false,
		EcommerceEnabled:             false,
		EcommerceVideoEnabled:        false,
	}
}

func (s *Service) FeatureAvailability() (*PublicFeatureAvailability, error) {
	setting, value, err := s.readFeatureAvailability()
	if err != nil {
		return nil, err
	}
	return publicFeatureAvailability(setting, value), nil
}

func (s *Service) AdminFeatureAvailability(actor *model.User) (*PublicFeatureAvailability, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	return s.FeatureAvailability()
}

func (s *Service) UpdateFeatureAvailability(actor *model.User, value FeatureAvailability) (*PublicFeatureAvailability, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	current, before, err := s.readFeatureAvailability()
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	setting := model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: string(encoded), UpdatedBy: actor.ID}
	if current != nil {
		setting.CreatedAt = current.CreatedAt
	}
	if err := s.repo.SaveSystemSetting(&setting); err != nil {
		return nil, err
	}
	s.clearPolicyCaches()
	if err := s.appendAdminAudit(actor, "feature_availability.update", "system_setting", featureAvailabilitySettingKey, "更新功能开放配置", map[string]any{"before": before, "after": value}); err != nil {
		return nil, err
	}
	return publicFeatureAvailability(&setting, value), nil
}

func (s *Service) FeatureEnabled(feature string) (bool, error) {
	definition, ok := featureDefinitionFor(feature)
	if !ok {
		return false, unknownFeatureError(feature)
	}
	_, value, err := s.readFeatureAvailability()
	if err != nil {
		return false, err
	}
	return definition.get(value), nil
}

func (s *Service) RequireFeature(feature string) error {
	definition, ok := featureDefinitionFor(feature)
	if !ok {
		return unknownFeatureError(feature)
	}
	enabled, err := s.FeatureEnabled(feature)
	if err != nil {
		return err
	}
	if enabled {
		return nil
	}
	return featureDisabledError(definition)
}

func (s *Service) readFeatureAvailability() (*model.SystemSetting, FeatureAvailability, error) {
	setting, err := s.repo.SystemSettingOptional(featureAvailabilitySettingKey)
	if err != nil {
		return nil, FeatureAvailability{}, err
	}
	value, err := decodeFeatureAvailability(setting)
	if err != nil {
		return nil, FeatureAvailability{}, err
	}
	return setting, value, nil
}

func publicFeatureAvailability(setting *model.SystemSetting, value FeatureAvailability) *PublicFeatureAvailability {
	result := &PublicFeatureAvailability{FeatureAvailability: value, Configured: setting != nil}
	if setting != nil {
		result.UpdatedBy = setting.UpdatedBy
		result.UpdatedAt = setting.UpdatedAt
	}
	result.Catalog = featureCatalog(value, result.Revision)
	return result
}

// featureAvailabilityDefinition is the registered policysettings contract for
// the feature_availability row. Default is the merge base so legacy partial
// rows keep the documented defaults for fields they never stored.
var featureAvailabilityDefinition = policysettings.Definition[FeatureAvailability]{
	Key:     featureAvailabilitySettingKey,
	Default: DefaultFeatureAvailability,
	Validate: func(context.Context, FeatureAvailability) error {
		return validateFeatureRegistry()
	},
	AuditAction: "feature_availability.update",
}

func decodeFeatureAvailability(setting *model.SystemSetting) (FeatureAvailability, error) {
	var raw []byte
	if setting != nil {
		raw = []byte(setting.ValueJSON)
	}
	return featureAvailabilityDefinition.Decode(context.Background(), raw)
}

// PublicFeatureAvailability projects the persisted feature flags without
// exposing the platform service internals to compatibility callers.
func ProjectFeatureAvailability(setting *model.SystemSetting, value FeatureAvailability) *PublicFeatureAvailability {
	return publicFeatureAvailability(setting, value)
}
