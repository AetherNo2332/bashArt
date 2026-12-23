package agentgateway

import (
	"testing"
	"time"

	"bashart/backend/capability/agentgateway/api"
	"bashart/backend/capability/agentgateway/api/contracttest"
	identityapi "bashart/backend/capability/identity/api"
)

// TestAgentGatewayContract runs the api/contracttest suite against the wired
// module. Run is generic so this file never has to name api.Deps: ports
// declared in api/deps.go may only be referenced by assembly/, module.go and
// api/** (guard G3), and a root-level test is none of those.
func TestAgentGatewayContract(t *testing.T) {
	contracttest.Run(t, New)
}

func TestNew_ReturnsNoModuleOnError(t *testing.T) {
	deps, _ := contracttest.NewDeps()
	deps.Config.NodeBaseURL = ""
	module, err := New(deps)
	if err == nil {
		t.Fatal("New accepted invalid dependencies")
	}
	if module != nil {
		t.Fatalf("New returned a module together with error %v", err)
	}
}

func TestNew_AppliesDefaults(t *testing.T) {
	deps, _ := contracttest.NewDeps()
	module, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if module.delegationTTL != api.DefaultDelegationTTL || module.delegationTTL.Seconds() != 86400 {
		t.Fatalf("default delegation TTL = %s, want 86400s", module.delegationTTL)
	}
	if module.approvalTTL != api.DefaultApprovalTTL || module.approvalTTL.Minutes() != 30 {
		t.Fatalf("default approval TTL = %s, want 30m", module.approvalTTL)
	}
	if module.clockSkew != api.DefaultClockSkew || module.clockSkew.Seconds() != 5 {
		t.Fatalf("default clock skew = %s, want 5s", module.clockSkew)
	}
	// An explicit zero is distinguishable from an unset zero and disables the
	// skew allowance instead of being silently replaced by the 5s default.
	explicitZero, _ := contracttest.NewDeps()
	explicitZero.Config.ClockSkew = 0
	explicitZero.Config.ClockSkewSet = true
	zeroModule, err := New(explicitZero)
	if err != nil {
		t.Fatalf("New with explicit zero clock skew: %v", err)
	}
	if zeroModule.clockSkew != 0 {
		t.Fatalf("explicit zero clock skew = %s, want 0", zeroModule.clockSkew)
	}
	if module.now == nil {
		t.Fatal("default clock is nil")
	}
}

func TestModule_SignsDelegationWithTheConfiguredLifetime(t *testing.T) {
	deps, _ := contracttest.NewDeps()
	module, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	signed, err := module.SignDelegation(identityapi.Principal{UserID: "alice", SessionID: "login-session-1"})
	if err != nil {
		t.Fatalf("sign delegation: %v", err)
	}
	now := deps.Now()
	claims, err := VerifyDelegation(signed, deps.Config.DelegationKey, now, api.DefaultClockSkew)
	if err != nil {
		t.Fatalf("verify delegation: %v", err)
	}
	if claims.Sub != "alice" || claims.Sid != "login-session-1" ||
		claims.Aud != api.DelegationAudience || claims.Scope != api.DelegationScope {
		t.Fatalf("claims = %+v", claims)
	}
	if claims.Exp != now.Add(api.DefaultDelegationTTL).Unix() {
		t.Fatalf("exp = %d, want %d", claims.Exp, now.Add(api.DefaultDelegationTTL).Unix())
	}
}

func TestModule_MintsAnApprovalCredentialOnlyForAnEligibleBinding(t *testing.T) {
	deps, _ := contracttest.NewDeps()
	module, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	now := deps.Now()
	binding := api.ApprovalBinding{
		ID: "appr_1", OwnerUserID: "alice", RunID: "run_1", OperationID: "op_1",
		Target: api.ApprovalTarget{Type: "asset", ID: "asset_1"}, DefinitionID: "critique.agent",
		DefinitionVersion: 2, ToolName: "critique.review.cancel", ToolVersion: 1,
		CallDigest: "digest-abc", Status: "pending",
		ExpiresAt: api.ApprovalExpiry{Time: now.Add(10 * time.Minute), Valid: true},
	}
	credential, ok, err := module.ApprovalCredential(binding)
	if err != nil || !ok || credential == "" {
		t.Fatalf("eligible binding: credential=%q ok=%v err=%v", credential, ok, err)
	}
	verified, err := VerifyApproval(credential, deps.Config.ApprovalKey, now, api.DefaultClockSkew)
	if err != nil {
		t.Fatalf("verify approval credential: %v", err)
	}
	if verified.ApprovalID != "appr_1" || verified.OwnerUserID != "alice" || verified.Target.ID != "asset_1" {
		t.Fatalf("verified claims = %+v", verified)
	}
	// An expired pending row never receives a credential.
	expired := binding
	expired.ExpiresAt = api.ApprovalExpiry{Time: now.Add(-time.Minute), Valid: true}
	if credential, ok, err := module.ApprovalCredential(expired); err != nil || ok || credential != "" {
		t.Fatalf("expired binding: credential=%q ok=%v err=%v", credential, ok, err)
	}
	// An incomplete binding is not eligible either.
	incomplete := binding
	incomplete.CallDigest = ""
	if credential, ok, err := module.ApprovalCredential(incomplete); err != nil || ok || credential != "" {
		t.Fatalf("incomplete binding: credential=%q ok=%v err=%v", credential, ok, err)
	}
}
