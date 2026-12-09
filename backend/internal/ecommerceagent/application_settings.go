package ecommerceagent

import (
	"encoding/json"
	"errors"
	"strings"
)

// ecommerceAgentSettingKey stores the older two-model choice. It is only read
// as a fallback while the stage configuration has not been saved yet.
const ecommerceAgentSettingKey = "ecommerce_agent_planning_model"

// AgentModelRef identifies one catalog text model: a logical model or
// one channel model row (the channel and key are copied for routing checks).
type AgentModelRef struct {
	LogicalModelID string `json:"logicalModelId,omitempty"`
	ChannelModelID string `json:"channelModelId,omitempty"`
	ChannelID      string `json:"channelId,omitempty"`
	ModelKey       string `json:"modelKey,omitempty"`
}

// AgentSetting is the model each /ecommerce analysis task must use.
// The top-level fields are the planning model (copy, storyboard and image
// prompts), kept flat for existing clients. Vision runs product recognition
// and the four style directions; nil reuses planning.
type AgentSetting struct {
	LogicalModelID      string         `json:"logicalModelId"`
	ChannelModelID      string         `json:"channelModelId,omitempty"`
	ChannelID           string         `json:"channelId,omitempty"`
	ModelKey            string         `json:"modelKey,omitempty"`
	Vision              *AgentModelRef `json:"vision,omitempty"`
	ThinkingLevel       string         `json:"thinkingLevel,omitempty"`
	VisionThinkingLevel string         `json:"visionThinkingLevel,omitempty"`
}

func (setting AgentSetting) PlanningRef() AgentModelRef {
	return AgentModelRef{LogicalModelID: setting.LogicalModelID, ChannelModelID: setting.ChannelModelID, ChannelID: setting.ChannelID, ModelKey: setting.ModelKey}
}

// visionRef is the model the recognition stage must use.
func (setting AgentSetting) VisionRef() AgentModelRef {
	if setting.Vision != nil && (setting.Vision.LogicalModelID != "" || setting.Vision.ChannelModelID != "") {
		return *setting.Vision
	}
	return setting.PlanningRef()
}

// ecommerceTaskUsesModel reports whether a submitted text task routes to ref,
// so a page holding a stale stage model is refused instead of being billed.
func ecommerceTaskUsesModel(ref AgentModelRef, logicalModelID string, input map[string]any) bool {
	if ref.LogicalModelID != "" {
		return strings.TrimSpace(logicalModelID) == ref.LogicalModelID
	}
	if ref.ChannelModelID == "" {
		return true
	}
	config, _ := input["config"].(map[string]any)
	channelID := strings.TrimSpace(stringValue(config["channelId"]))
	modelKey := strings.TrimPrefix(strings.TrimSpace(stringValue(config["channelModelKey"])), "models/")
	if modelKey == "" {
		modelKey = strings.TrimPrefix(strings.TrimSpace(stringValue(config["model"])), "models/")
	}
	return strings.TrimSpace(logicalModelID) == "" && channelID == ref.ChannelID && modelKey == ref.ModelKey
}

// AgentSetting resolves the stage configuration into the two models
// the workbench submits: "商品视觉理解" reads the product images and proposes
// the four directions; "视觉设计总监" (or the marketing model it reuses) writes
// the copy, storyboard and image prompts. A primary model that is disabled or
// removed falls back to the configured backup.
func (s *CreativeApplication) EcommerceAgentSetting() (AgentSetting, error) {
	if err := s.ready(); err != nil {
		return AgentSetting{}, err
	}
	stages, saved, err := s.StoredOrchestrationSetting()
	if err != nil {
		return AgentSetting{}, err
	}
	legacy, err := s.legacyAgentSetting()
	if err != nil {
		return AgentSetting{}, err
	}
	if !saved {
		return legacy, nil
	}
	planningRole := stages.Director
	if planningRole.Reuse == "marketing" || EmptyOrchestrationModel(planningRole.Model) {
		planningRole = stages.Marketing
	}
	planning, ok := s.ecommerceStageModelRef(planningRole)
	if !ok {
		planning = legacy.PlanningRef()
		planningRole.ThinkingLevel = ""
	}
	vision, ok := s.ecommerceStageModelRef(stages.Vision)
	if !ok {
		vision = legacy.VisionRef()
		stages.Vision.ThinkingLevel = ""
	}
	setting := AgentSetting{
		LogicalModelID: planning.LogicalModelID, ChannelModelID: planning.ChannelModelID, ChannelID: planning.ChannelID, ModelKey: planning.ModelKey,
		ThinkingLevel: planningRole.ThinkingLevel, VisionThinkingLevel: stages.Vision.ThinkingLevel,
	}
	if vision != planning {
		setting.Vision = &vision
	}
	return setting, nil
}

// ecommerceStageModelRef returns the first usable model of a stage: the primary
// model, or the backup when the primary is no longer enabled.
func (s *CreativeApplication) ecommerceStageModelRef(role OrchestrationRole) (AgentModelRef, bool) {
	for _, choice := range []OrchestrationModel{role.Model, role.Fallback} {
		if EmptyOrchestrationModel(choice) {
			continue
		}
		if choice.LogicalModelID != "" {
			item, err := s.repo.LogicalModel(choice.LogicalModelID)
			if err == nil && item.Enabled && !item.Archived {
				return AgentModelRef{LogicalModelID: item.ID}, true
			}
			continue
		}
		item, err := s.repo.ChannelModel(choice.ChannelModelID)
		if err != nil || !item.Enabled || item.Deleted || item.Capability != "text" || !item.PriceConfigured {
			continue
		}
		channels, err := s.repo.SystemChannelsByIDs([]string{item.ChannelID}, false)
		if err != nil || len(channels) != 1 || !channels[0].Enabled {
			continue
		}
		return AgentModelRef{ChannelModelID: item.ID, ChannelID: item.ChannelID, ModelKey: item.ModelKey}, true
	}
	return AgentModelRef{}, false
}

func (s *CreativeApplication) legacyAgentSetting() (AgentSetting, error) {
	row, err := s.repo.SystemSetting(ecommerceAgentSettingKey)
	if errors.Is(err, ErrCreativeNotFound) {
		models, catalogErr := s.deps.Models.CreativeDefaultVisionModels()
		if catalogErr != nil {
			return AgentSetting{}, catalogErr
		}
		for _, item := range models {
			if item.Capability == "text" && item.Available && item.ImageMax > 0 {
				return AgentSetting{LogicalModelID: item.ID}, nil
			}
		}
		return AgentSetting{}, nil
	}
	if err != nil {
		return AgentSetting{}, err
	}
	var setting AgentSetting
	if err := json.Unmarshal([]byte(row.ValueJSON), &setting); err != nil {
		return AgentSetting{}, err
	}
	return setting, nil
}
