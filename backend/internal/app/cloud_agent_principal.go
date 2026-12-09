package app

import (
	"errors"
	"strings"
	"time"
	"yingce/backend/internal/kernel"

	"gorm.io/gorm"
	"yingce/backend/internal/authz"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

// cloudAgentPrincipal mints the identity used by cloud agent read and write
// paths. A Pi run must carry a live worker/session lease and is minted through
// authz.Factory.Agent, so the actor is the run and the owner is its account.
//
// canvas-cli and legacy non-Pi runs are human-operated sessions, not agent
// runs. They receive the authenticated creator's user principal instead of
// impersonating an agent; CLOUD-AGENT-CLI-01 tracks moving them onto a typed
// session contract. Prewarm has the same rule and is tracked separately as
// CLOUD-AGENT-PREWARM-01.
func cloudAgentPrincipal(repo *repository.Repository, run *model.CloudAgentExecution, capabilities ...identity.Capability) (identity.Principal, error) {
	if repo == nil || run == nil || strings.TrimSpace(run.ID) == "" || strings.TrimSpace(run.UserID) == "" {
		return identity.Principal{}, kernel.Forbidden("Agent 运行身份不完整")
	}
	requested, err := cloudAgentRequestedCapabilities(capabilities...)
	if err != nil {
		return identity.Principal{}, err
	}
	user, err := cloudAgentActiveUser(repo, run.UserID)
	if err != nil {
		return identity.Principal{}, err
	}
	if run.Engine != "pi" {
		return cloudAgentUserPrincipal(user, "agent:"+run.ID, requested)
	}
	session, err := cloudAgentPiSessionLease(repo, run)
	if err != nil {
		return identity.Principal{}, err
	}
	return cloudAgentAgentPrincipal(run, session, requested)
}

func cloudAgentRunPrincipal(repo *repository.Repository, state *cloudAgentRuntime, userID string, capabilities ...identity.Capability) (identity.Principal, error) {
	if repo == nil || state == nil || strings.TrimSpace(state.RuntimeRunID) == "" || strings.TrimSpace(userID) == "" {
		return identity.Principal{}, kernel.Forbidden("Agent 运行身份不完整")
	}
	if state.RuntimeRunID == "prewarm" {
		// Prewarm runs before a durable run/lease exists. It is the authenticated
		// creator reading its own canvas, never an agent run identity.
		return cloudAgentUserPrincipalForID(repo, userID, "prewarm", capabilities...)
	}
	run, err := repo.CloudAgent(userID, state.RuntimeRunID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return identity.Principal{}, kernel.Forbidden("Agent 运行不存在")
	}
	if err != nil {
		return identity.Principal{}, kernel.WrapAppError(500, "读取 Agent 运行失败", err)
	}
	return cloudAgentPrincipal(repo, run, capabilities...)
}

func cloudAgentRequestedCapabilities(capabilities ...identity.Capability) (identity.CapabilitySet, error) {
	requested := identity.NewCapabilitySet(capabilities...)
	if requested.Empty() || !requested.Valid() {
		return nil, kernel.Forbidden("Agent 运行未申请有效能力")
	}
	for _, capability := range requested {
		if capability != identity.CapabilityRead && capability != identity.CapabilityWrite {
			return nil, kernel.Forbidden("Agent 运行申请了越权能力")
		}
	}
	return requested, nil
}

func cloudAgentActiveUser(repo *repository.Repository, userID string) (*model.User, error) {
	user, err := repo.User(userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.Forbidden("Agent 运行账号不存在")
	}
	if err != nil {
		return nil, kernel.WrapAppError(500, "读取 Agent 运行账号失败", err)
	}
	if user == nil || user.Status != model.UserStatusActive {
		return nil, kernel.Forbidden("Agent 运行账号不可用")
	}
	return user, nil
}

func cloudAgentPiSessionLease(repo *repository.Repository, run *model.CloudAgentExecution) (*model.CloudAgentPiSession, error) {
	if strings.TrimSpace(run.LeaseOwner) == "" || run.LeaseExpiresAt == nil || !run.LeaseExpiresAt.After(time.Now()) {
		return nil, kernel.Forbidden("Agent 运行租约无效")
	}
	workerID, runEpoch, runHasEpoch, err := parsePiAgentLeaseOwner(run.LeaseOwner)
	if err != nil || workerID == "" {
		return nil, kernel.Forbidden("Agent 运行租约无效")
	}
	conversationID := kernel.FirstNonEmpty(run.ConversationID, run.ID)
	session, err := repo.CloudAgentPiLease(run.UserID, conversationID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.Forbidden("Agent 会话租约不存在")
	}
	if err != nil {
		return nil, kernel.WrapAppError(500, "读取 Agent 会话租约失败", err)
	}
	if session == nil || session.ActiveRunID != run.ID || session.LeaseExpiresAt == nil || !session.LeaseExpiresAt.After(time.Now()) || session.LeaseEpoch <= 0 {
		return nil, kernel.Forbidden("Agent 会话租约无效")
	}
	sessionWorkerID, sessionEpoch, sessionHasEpoch, err := parsePiAgentLeaseOwner(session.LeaseOwner)
	if err != nil || sessionWorkerID != workerID {
		return nil, kernel.Forbidden("Agent 会话租约不属于当前运行")
	}
	if runHasEpoch && (!sessionHasEpoch || runEpoch != sessionEpoch) {
		return nil, kernel.Forbidden("Agent 会话租约世代不匹配")
	}
	if sessionHasEpoch && session.LeaseEpoch != sessionEpoch {
		return nil, kernel.Forbidden("Agent 会话租约世代不一致")
	}
	return session, nil
}

func cloudAgentAgentPrincipal(run *model.CloudAgentExecution, session *model.CloudAgentPiSession, capabilities identity.CapabilitySet) (identity.Principal, error) {
	expiresAt := *run.LeaseExpiresAt
	if session.LeaseExpiresAt.Before(expiresAt) {
		expiresAt = *session.LeaseExpiresAt
	}
	principal, err := authz.NewFactory().Agent(authz.AgentFacts{
		WorkerID:     cloudAgentLeaseWorkerID(run.LeaseOwner),
		OwnerID:      run.UserID,
		UserID:       run.UserID,
		RunID:        run.ID,
		Epoch:        session.LeaseEpoch,
		ExpiresAt:    expiresAt,
		ClientID:     "agent:" + run.ID,
		Capabilities: capabilities,
	})
	if err != nil {
		return identity.Principal{}, kernel.Forbidden("Agent 运行能力不足")
	}
	// Legacy canvas command checks still read ID/OwnerID/Scopes during the
	// migration. Keep only the canvas aliases already present in the minted
	// capability set; ID-08 tracks deleting this bridge.
	principal.Scopes = cloudAgentLegacyScopes(principal.Capabilities)
	return principal, nil
}

func cloudAgentLeaseWorkerID(owner string) string {
	workerID, _, _, err := parsePiAgentLeaseOwner(owner)
	if err != nil {
		return ""
	}
	return workerID
}

func cloudAgentUserPrincipal(user *model.User, clientID string, capabilities identity.CapabilitySet) (identity.Principal, error) {
	role := authz.AccountRoleUser
	if user.Role == model.UserRoleAdmin {
		role = authz.AccountRoleAdmin
	}
	principal, err := authz.NewFactory().User(authz.UserFacts{
		ID:           user.ID,
		Role:         role,
		Status:       authz.AccountStatusActive,
		ClientID:     clientID,
		Capabilities: capabilities,
	})
	if err != nil {
		return identity.Principal{}, kernel.Forbidden("Agent 运行能力不足")
	}
	principal.Scopes = cloudAgentLegacyScopes(principal.Capabilities)
	return principal, nil
}

func cloudAgentUserPrincipalForID(repo *repository.Repository, userID, clientID string, capabilities ...identity.Capability) (identity.Principal, error) {
	requested, err := cloudAgentRequestedCapabilities(capabilities...)
	if err != nil {
		return identity.Principal{}, err
	}
	user, err := cloudAgentActiveUser(repo, userID)
	if err != nil {
		return identity.Principal{}, err
	}
	return cloudAgentUserPrincipal(user, clientID, requested)
}

// cloudAgentCanvasCommandService returns the strict canvas command service used
// by agent read/write paths. It never falls back to an empty ServiceOptions
// service that only proves self-ownership.
func cloudAgentCanvasCommandService(repo *repository.Repository, services ...*Service) (*commands.Service, error) {
	if service := firstService(services...); service != nil {
		cs, _, err := service.CanvasCommandServicesStrict()
		return cs, err
	}
	if repo == nil {
		return nil, commands.ErrRepositoryRequired
	}
	authorizer, err := canvasadapter.NewAuthorizer(canvasadapter.AuthorizerOptions{Repository: repo})
	if err != nil {
		return nil, err
	}
	return commands.NewServiceStrict(repo, commands.ServiceOptions{Authorize: canvasadapter.CommandAuthorizer(authorizer)})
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
