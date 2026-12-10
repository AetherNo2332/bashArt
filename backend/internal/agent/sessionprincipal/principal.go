// Package sessionprincipal mints Agent identities from owner-scoped account and
// lease facts. Business command authorization remains a separate capability.
package sessionprincipal

import (
	"errors"
	"reflect"
	"strings"
	"time"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrUnavailable = errors.New("Agent principal store is not configured")

type Store interface {
	User(userID string) (*model.User, error)
	CloudAgent(userID, runID string) (*model.CloudAgentExecution, error)
	CloudAgentPiLease(userID, conversationID string) (*model.CloudAgentPiSession, error)
	Missing(error) bool
}

func available(store Store) bool {
	if store == nil {
		return false
	}
	v := reflect.ValueOf(store)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return !v.IsNil()
	default:
		return true
	}
}

func Requested(capabilities ...identity.Capability) (identity.CapabilitySet, error) {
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

func activeUser(store Store, userID string) (*model.User, error) {
	user, err := store.User(userID)
	if store.Missing(err) {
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

func ForRun(store Store, run *model.CloudAgentExecution, capabilities ...identity.Capability) (identity.Principal, error) {
	if !available(store) {
		return identity.Principal{}, ErrUnavailable
	}
	if run == nil || strings.TrimSpace(run.ID) == "" || strings.TrimSpace(run.UserID) == "" {
		return identity.Principal{}, kernel.Forbidden("Agent 运行身份不完整")
	}
	requested, err := Requested(capabilities...)
	if err != nil {
		return identity.Principal{}, err
	}
	user, err := activeUser(store, run.UserID)
	if err != nil {
		return identity.Principal{}, err
	}
	if run.Engine != "pi" {
		return User(user, "agent:"+run.ID, requested)
	}
	session, err := SessionLease(store, run, time.Now())
	if err != nil {
		return identity.Principal{}, err
	}
	return mintAgent(run, session, requested)
}

func ForState(store Store, userID, runtimeRunID string, capabilities ...identity.Capability) (identity.Principal, error) {
	if !available(store) {
		return identity.Principal{}, ErrUnavailable
	}
	if strings.TrimSpace(runtimeRunID) == "" || strings.TrimSpace(userID) == "" {
		return identity.Principal{}, kernel.Forbidden("Agent 运行身份不完整")
	}
	if runtimeRunID == "prewarm" {
		return UserForID(store, userID, "prewarm", capabilities...)
	}
	run, err := store.CloudAgent(userID, runtimeRunID)
	if store.Missing(err) {
		return identity.Principal{}, kernel.Forbidden("Agent 运行不存在")
	}
	if err != nil {
		return identity.Principal{}, kernel.WrapAppError(500, "读取 Agent 运行失败", err)
	}
	return ForRun(store, run, capabilities...)
}

func SessionLease(store Store, run *model.CloudAgentExecution, now time.Time) (*model.CloudAgentPiSession, error) {
	if !available(store) {
		return nil, ErrUnavailable
	}
	if run == nil || strings.TrimSpace(run.LeaseOwner) == "" || run.LeaseExpiresAt == nil || !run.LeaseExpiresAt.After(now) {
		return nil, kernel.Forbidden("Agent 运行租约无效")
	}
	workerID, runEpoch, runHasEpoch, err := pi.ParseLeaseOwner(run.LeaseOwner)
	if err != nil || workerID == "" {
		return nil, kernel.Forbidden("Agent 运行租约无效")
	}
	conversationID := kernel.FirstNonEmpty(run.ConversationID, run.ID)
	session, err := store.CloudAgentPiLease(run.UserID, conversationID)
	if store.Missing(err) {
		return nil, kernel.Forbidden("Agent 会话租约不存在")
	}
	if err != nil {
		return nil, kernel.WrapAppError(500, "读取 Agent 会话租约失败", err)
	}
	if err := validSession(session, run.ID, now); err != nil {
		return nil, err
	}
	sessionWorkerID, sessionEpoch, sessionHasEpoch, err := pi.ParseLeaseOwner(session.LeaseOwner)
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

func validSession(session *model.CloudAgentPiSession, runID string, now time.Time) error {
	if session == nil || session.ActiveRunID != runID || session.LeaseExpiresAt == nil || !session.LeaseExpiresAt.After(now) || session.LeaseEpoch <= 0 {
		return kernel.Forbidden("Agent 会话租约无效")
	}
	return nil
}

func mintAgent(run *model.CloudAgentExecution, session *model.CloudAgentPiSession, capabilities identity.CapabilitySet) (identity.Principal, error) {
	if run == nil || session == nil || run.LeaseExpiresAt == nil || session.LeaseExpiresAt == nil {
		return identity.Principal{}, kernel.Forbidden("Agent 运行租约无效")
	}
	expiresAt := *run.LeaseExpiresAt
	if session.LeaseExpiresAt.Before(expiresAt) {
		expiresAt = *session.LeaseExpiresAt
	}
	workerID, _, _, err := pi.ParseLeaseOwner(run.LeaseOwner)
	if err != nil {
		return identity.Principal{}, kernel.Forbidden("Agent 运行租约无效")
	}
	principal, err := authz.NewFactory().Agent(authz.AgentFacts{WorkerID: workerID, OwnerID: run.UserID, UserID: run.UserID, RunID: run.ID, Epoch: session.LeaseEpoch, ExpiresAt: expiresAt, ClientID: "agent:" + run.ID, Capabilities: capabilities})
	if err != nil {
		return identity.Principal{}, kernel.Forbidden("Agent 运行能力不足")
	}
	principal.Scopes = LegacyScopes(principal.Capabilities)
	return principal, nil
}

func User(user *model.User, clientID string, capabilities identity.CapabilitySet) (identity.Principal, error) {
	if user == nil || user.Status != model.UserStatusActive {
		return identity.Principal{}, kernel.Forbidden("Agent 运行账号不可用")
	}
	role := authz.AccountRoleUser
	if user.Role == model.UserRoleAdmin {
		role = authz.AccountRoleAdmin
	}
	principal, err := authz.NewFactory().User(authz.UserFacts{ID: user.ID, Role: role, Status: authz.AccountStatusActive, ClientID: clientID, Capabilities: capabilities})
	if err != nil {
		return identity.Principal{}, kernel.Forbidden("Agent 运行能力不足")
	}
	principal.Scopes = LegacyScopes(principal.Capabilities)
	return principal, nil
}

func UserForID(store Store, userID, clientID string, capabilities ...identity.Capability) (identity.Principal, error) {
	if !available(store) {
		return identity.Principal{}, ErrUnavailable
	}
	requested, err := Requested(capabilities...)
	if err != nil {
		return identity.Principal{}, err
	}
	user, err := activeUser(store, userID)
	if err != nil {
		return identity.Principal{}, err
	}
	return User(user, clientID, requested)
}

func LegacyScopes(capabilities identity.CapabilitySet) []string {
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
