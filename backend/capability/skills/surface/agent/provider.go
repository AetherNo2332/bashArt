// Package agent is the skills-owned read-only provider for the Agent tool
// catalog. It freezes the skill.file.read contract: one readable text file of
// a pinned skill version, paged by Unicode rune and never written.
package agent

import (
	"context"
	"encoding/json"
	"errors"

	skillsapi "bashart/backend/capability/skills/api"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/toolapi"
)

// ToolFileRead is the fully qualified skill.file.read tool name.
const ToolFileRead = "skill.file.read"

// Read limits for skill.file.read. Offset and limit are measured in Unicode
// runes so a page never cuts a multi-byte character in half.
const (
	DefaultReadLimit  = 12_000
	MaxReadLimit      = 12_000
	MaxReadPathLength = 1000
)

// Reader is the narrow read-only skills seam the provider depends on.
// ReadSkillVersionFiles authorizes visibility for principal on every call and
// returns the immutable file snapshot of the requested version.
type Reader interface {
	ReadSkillVersionFiles(ctx context.Context, principal identity.Principal, skillID, versionID string) (skillsapi.SaveSkillFilesResult, error)
}

// PrincipalDirectory resolves the live trusted principal of a caller user id.
// The provider never trusts role or capability claims from the model args.
type PrincipalDirectory interface {
	TaskPrincipal(ctx context.Context, userID string) (identity.Principal, error)
}

// Deps is the provider's complete dependency statement.
type Deps struct {
	Skills     Reader
	Principals PrincipalDirectory
}

// Provider implements toolapi.Provider for skill.file.read. It holds only the
// immutable read seams; every Invoke re-resolves the live principal and
// re-reads the pinned immutable version.
type Provider struct {
	skills     Reader
	principals PrincipalDirectory
}

// New validates and builds the read-only provider.
func New(deps Deps) (*Provider, error) {
	if deps.Skills == nil {
		return nil, errors.New("skills/agent: Skills reader is required")
	}
	if deps.Principals == nil {
		return nil, errors.New("skills/agent: Principals directory is required")
	}
	return &Provider{skills: deps.Skills, principals: deps.Principals}, nil
}

// FileReadArgs is the model-controlled input of skill.file.read. A frozen
// skill version is not a model input: the trusted call envelope carries it.
type FileReadArgs struct {
	SkillID string `json:"skill_id"`
	Path    string `json:"path"`
	Offset  int    `json:"offset,omitempty"`
	Limit   int    `json:"limit,omitempty"`
}

// FileReadResult is the JSON payload returned inside the tool result content.
type FileReadResult struct {
	SkillID    string `json:"skill_id"`
	VersionID  string `json:"version_id"`
	Path       string `json:"path"`
	Offset     int    `json:"offset"`
	Limit      int    `json:"limit"`
	TotalRunes int    `json:"total_runes"`
	HasMore    bool   `json:"has_more"`
	Content    string `json:"content"`
}

// Tools returns the immutable read-only tool catalog of skills.
func (p *Provider) Tools() []toolapi.Spec {
	return []toolapi.Spec{
		{
			Name:     toolapi.Name(ToolFileRead),
			Version:  1,
			Surfaces: []string{"agent"},
			// Every scope that may use skill.file.read is declared explicitly.
			// platform is intentionally included; there is no implicit
			// cross-scope or platform -> global mapping.
			Scopes:       []string{"platform", "canvas", "drama", "drama_episode"},
			InputSchema:  json.RawMessage(`{"type":"object","additionalProperties":false,"required":["skill_id","path"],"properties":{"skill_id":{"type":"string","minLength":1},"path":{"type":"string","minLength":1,"maxLength":1000},"offset":{"type":"integer","minimum":0,"default":0},"limit":{"type":"integer","minimum":1,"maximum":12000,"default":12000}}}`),
			OutputSchema: json.RawMessage(`{"type":"object","required":["skill_id","version_id","path","offset","limit","total_runes","has_more","content"],"properties":{"skill_id":{"type":"string"},"version_id":{"type":"string"},"path":{"type":"string"},"offset":{"type":"integer"},"limit":{"type":"integer"},"total_runes":{"type":"integer"},"has_more":{"type":"boolean"},"content":{"type":"string"}}}`),
			Write:        false,
			Approval:     toolapi.ApprovalNone,
		},
	}
}

// Invoke is completed by the skills capability implementation. The frozen
// shape above is the contract; until wired it fails closed as an internal
// tool error.
func (p *Provider) Invoke(ctx context.Context, call toolapi.Call) (toolapi.Result, error) {
	return toolapi.Result{}, &toolapi.Error{Class: toolapi.ErrInternal, Message: "skill.file.read is not implemented"}
}

var _ toolapi.Provider = (*Provider)(nil)
