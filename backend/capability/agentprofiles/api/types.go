// Package api holds the value shapes of capability/agentprofiles: versioned
// skill declarations, versioned agent profiles and the frozen run snapshot.
// It has no functions, interfaces or IO; validation lives in the profile
// invariant subpackage.
package api

import "bashart/backend/foundation/toolapi"

// Skill is one immutable skill version. ContentHash identifies the body;
// Tools names fully-qualified registered tools this skill is allowed to use.
type Skill struct {
	ID           string   `json:"id"`
	Version      int      `json:"version"`
	ContentHash  string   `json:"content_hash"`
	Tools        []string `json:"tools,omitempty"`
	Instructions string   `json:"instructions,omitempty"`
}

// Profile is one immutable agent profile version. AllowedTools is the
// authorization ceiling for that profile; SkillIDs are exact "<id>@v<n>"
// references, never "latest". ModelID names a model frozen in the snapshot.
type Profile struct {
	ID                  string   `json:"id"`
	Version             int      `json:"version"`
	SystemPrompt        string   `json:"system_prompt"`
	ModelID             string   `json:"model_id"`
	PermissionMode      string   `json:"permission_mode"`
	AllowedTools        []string `json:"allowed_tools,omitempty"`
	SkillIDs            []string `json:"skill_ids,omitempty"`
	MaxSteps            int      `json:"max_steps"`
	MaxCostMicrocredits int64    `json:"max_cost_microcredits"`
	MaxOutputTokens     int      `json:"max_output_tokens"`
}

// Request selects one exact profile version. Version is required: resolution
// never silently picks the latest version.
type Request struct {
	ProfileID string `json:"profile_id"`
	Version   int    `json:"version"`
}

// Snapshot is the frozen run definition: the exact profile, resolved skills
// and resolved tool specs. Recovery verifies this snapshot; it never rebinds
// to a newer profile or a different tool catalog.
type Snapshot struct {
	DefinitionID        string         `json:"definition_id"`
	DefinitionVersion   int            `json:"definition_version"`
	SystemPrompt        string         `json:"system_prompt"`
	ModelID             string         `json:"model_id"`
	PermissionMode      string         `json:"permission_mode"`
	MaxSteps            int            `json:"max_steps"`
	MaxCostMicrocredits int64          `json:"max_cost_microcredits"`
	MaxOutputTokens     int            `json:"max_output_tokens"`
	Tools               []toolapi.Spec `json:"tools"`
	Skills              []Skill        `json:"skills"`
	CatalogHash         string         `json:"catalog_hash"`
	DefinitionHash      string         `json:"definition_hash"`
}
