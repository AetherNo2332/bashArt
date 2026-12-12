package drama

import (
	"encoding/json"
	"fmt"
	"strings"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
)

type fixtureModels struct {
	repo   *repository.Repository
	skills *skills.Service
}

var _ ModelPort = fixtureModels{}

func (f fixtureModels) UserAccess(user string) (*logicalmodel.Access, error) {
	return &logicalmodel.Access{UserID: user, AllowsChannel: func(id string) bool { return id == "ch" }}, nil
}
func (f fixtureModels) CapabilityRaw(choice ModelChoice) (json.RawMessage, error) {
	row, err := f.repo.ChannelModelByKey(choice.ChannelID, choice.ModelKey)
	if err != nil {
		return nil, runtimeFixtureStoreError(err)
	}
	config, err := generation.DecodeModelCapabilityConfig(row.CapabilityConfigJSON)
	if err != nil {
		return nil, err
	}
	return json.Marshal(config)
}
func (f fixtureModels) ModelCatalogStateRaw(access *logicalmodel.Access, _ json.RawMessage) (json.RawMessage, error) {
	channel := logicalmodel.PublicChannelCatalog{ID: "ch", Name: "fixture", Models: []logicalmodel.PublicChannelModel{}}
	type hidden struct {
		ExplicitChannelLabel string
		CapabilitySpec       json.RawMessage
	}
	hiddenModels := []hidden{}
	for _, key := range []string{"text", "image", "video"} {
		if access == nil || !access.AllowsChannel("ch") {
			return nil, fmt.Errorf("fixture channel access denied")
		}
		row, err := f.repo.ChannelModelByKey("ch", key)
		if err != nil {
			return nil, err
		}
		raw, err := f.CapabilityRaw(ModelChoice{ChannelID: "ch", ModelKey: key})
		if err != nil {
			return nil, err
		}
		var config generation.ModelCapabilityConfig
		if err := decodeJSON(raw, &config); err != nil {
			return nil, err
		}
		spec, err := generation.CapabilitySpecFromModelCapabilityConfig(&config, key)
		if err != nil {
			return nil, err
		}
		specRaw, err := json.Marshal(spec)
		if err != nil {
			return nil, err
		}
		channel.Models = append(channel.Models, logicalmodel.PublicChannelModel{ID: row.ID, ModelKey: key, DisplayName: key, Capability: key, Available: row.Enabled, Protocol: row.Protocol})
		hiddenModels = append(hiddenModels, hidden{CapabilitySpec: specRaw})
	}
	return json.Marshal(struct {
		Record logicalmodel.ModelCatalogResponse
		Hidden [][]hidden
	}{
		Record: logicalmodel.ModelCatalogResponse{Channels: []logicalmodel.PublicChannelCatalog{channel}}, Hidden: [][]hidden{hiddenModels},
	})
}
func (fixtureModels) PublicLogicalModelsStateRaw(*logicalmodel.Access, json.RawMessage) (json.RawMessage, error) {
	return json.RawMessage("[]"), nil
}
func (fixtureModels) ResolveTaskLogicalModelStateRaw(*logicalmodel.Access, string, json.RawMessage, *logicalmodel.PinnedRoute) (json.RawMessage, error) {
	return nil, fmt.Errorf("fixture has no logical models")
}
func (fixtureModels) RouteCatalogStateRaw() (json.RawMessage, error) {
	return nil, fmt.Errorf("fixture has no logical routes")
}
func (fixtureModels) QuoteLogicalModelRaw(string, string, json.RawMessage) (json.RawMessage, error) {
	return nil, fmt.Errorf("fixture has no logical pricing")
}
func (fixtureModels) QuoteChannelModelRaw(string, json.RawMessage) (json.RawMessage, error) {
	return nil, fmt.Errorf("fixture has no channel pricing")
}
func (fixtureModels) FrontendModelsEnabled() (bool, error) { return false, nil }
func (f fixtureModels) WritingSkill(userID string, ref *SkillRef, label string) (*production.WritingSkill, error) {
	if ref == nil {
		return nil, nil
	}
	file, err := f.skills.SkillPackageFile(userID, ref.SkillID, ref.Path)
	if err != nil {
		return nil, kernel.BadAuthRequest(label + "技能「" + kernel.FirstNonEmpty(ref.SkillName, ref.SkillID) + "」不可用：" + err.Error())
	}
	if file.Binary || strings.TrimSpace(file.Content) == "" {
		return nil, kernel.BadAuthRequest(label + "技能文件 " + ref.Path + " 不是文本或为空")
	}
	return &production.WritingSkill{Name: kernel.FirstNonEmpty(ref.SkillName, ref.SkillID), Path: ref.Path, Content: file.Content}, nil
}

type VideoDurationConfig = generation.VideoDurationConfig
type VideoReferenceConfig = generation.VideoReferenceConfig
type VideoBooleanConfig = generation.VideoBooleanConfig
type VideoScreenSpecConfig = generation.VideoScreenSpecConfig
type CapabilitySpec = generation.CapabilitySpec
type OptionConstraint = generation.OptionConstraint
type CapabilityImageSize = generation.CapabilityImageSize
type CapabilityImageSizePreset = generation.CapabilityImageSizePreset
type canvasGenerationInput = generation.Input
type providerConfig = generation.Config
type modelCapabilityArgumentError = generation.CapabilityArgumentError

const DefaultVideoPromptMaxChars = generation.DefaultVideoPromptMaxChars

var videoDurationAllowed = generation.VideoDurationAllowed
var videoDurationAllowedLabel = generation.VideoDurationAllowedLabel
var videoDurationSupportLabel = generation.VideoDurationSupportLabel
var validateVideoTask = generation.ValidateVideoTask
var CapabilitySpecFromModelCapabilityConfig = generation.CapabilitySpecFromModelCapabilityConfig
var MatchCapability = logicalmodel.MatchCapability
var stringValue = kernel.StringValue

func metadataString(values map[string]any, key string) string { return kernel.StringValue(values[key]) }
