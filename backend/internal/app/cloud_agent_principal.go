package app

import (
	"errors"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// cloudAgentPrincipal mints the identity used by cloud agent read and write
// paths. The current run checkpoint does not persist the worker grant fields
// required by authz.AgentFacts, so this transition mints a user principal from
// the server-loaded account and caps capabilities at the requested read/write
// set. CLOUD-AGENT-01 tracks replacing these facts with a validated run grant
// in the R5 follow-up or R6.
func cloudAgentPrincipal(repo *repository.Repository, run *model.CloudAgentExecution, capabilities ...identity.Capability) (identity.Principal, error) {
	if repo == nil || run == nil || strings.TrimSpace(run.ID) == "" || strings.TrimSpace(run.UserID) == "" {
		return identity.Principal{}, Forbidden("Agent 运行身份不完整")
	}
	requested := identity.NewCapabilitySet(capabilities...)
	if requested.Empty() || !requested.Valid() {
		return identity.Principal{}, Forbidden("Agent 运行未申请有效能力")
	}
	for _, capability := range requested {
		if capability != identity.CapabilityRead && capability != identity.CapabilityWrite {
			return identity.Principal{}, Forbidden("Agent 运行申请了越权能力")
		}
	}
	user, err := repo.User(run.UserID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return identity.Principal{}, Forbidden("Agent 运行账号不存在")
	}
	if err != nil {
		return identity.Principal{}, WrapAppError(500, "读取 Agent 运行账号失败", err)
	}
	if user == nil || user.Status != model.UserStatusActive {
		return identity.Principal{}, Forbidden("Agent 运行账号不可用")
	}
	role := authz.AccountRoleUser
	if user.Role == model.UserRoleAdmin {
		role = authz.AccountRoleAdmin
	}
	principal, err := authz.NewFactory().User(authz.UserFacts{
		ID:           user.ID,
		Role:         role,
		Status:       authz.AccountStatusActive,
		ClientID:     "agent:" + run.ID,
		Capabilities: requested,
	})
	if err != nil {
		return identity.Principal{}, Forbidden("Agent 运行能力不足")
	}
	principal.Actor = identity.ActorRef{Kind: identity.ActorAgent, ID: run.ID}
	// Legacy canvas command checks still compare ID with OwnerID and require the
	// owner role alias. Keep those aliases scoped to the capability set above;
	// the actor remains the run and ID-08 tracks removing this bridge.
	principal.Role = "owner"
	principal.Scopes = cloudAgentLegacyScopes(principal.Capabilities)
	return principal, nil
}

func cloudAgentRunPrincipal(repo *repository.Repository, state *cloudAgentRuntime, userID string, capabilities ...identity.Capability) (identity.Principal, error) {
	if repo == nil || state == nil || strings.TrimSpace(state.RuntimeRunID) == "" || strings.TrimSpace(userID) == "" {
		return identity.Principal{}, Forbidden("Agent 运行身份不完整")
	}
	run, err := repo.CloudAgent(userID, state.RuntimeRunID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return identity.Principal{}, Forbidden("Agent 运行不存在")
	}
	if err != nil {
		return identity.Principal{}, WrapAppError(500, "读取 Agent 运行失败", err)
	}
	return cloudAgentPrincipal(repo, run, capabilities...)
}

// cloudAgentLegacyScopes bridges the canvas command service's current legacy
// scope checks. It only aliases capabilities already minted by authz and never
// restores the owner-wide legacy scope set. ID-08 remains open until the canvas
// command service consumes Actor/Owner/Capabilities directly.
func cloudAgentLegacyScopes(capabilities identity.CapabilitySet) []string {
	scopes := make([]string, 0, len(capabilities))
	for _, capability := range capabilities {
		switch capability {
		case identity.CapabilityRead:
			scopes = append(scopes, "canvas.read")
		case identity.CapabilityWrite:
			scopes = append(scopes, "canvas.write")
		}
	}
	return scopes
}
