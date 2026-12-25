package assembly

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"bashart/backend/capability/agentgateway"
	identityapi "bashart/backend/capability/identity/api"
	skillsapi "bashart/backend/capability/skills/api"
)

type agentWorkerFakeSkills struct {
	lastScope string
	snap      skillsapi.ResolvedSkillsSnapshot
	err       error
}

func (f *agentWorkerFakeSkills) ResolveSkills(_ context.Context, _ identityapi.Principal, scope string) (skillsapi.ResolvedSkillsSnapshot, error) {
	f.lastScope = scope
	if f.err != nil {
		return skillsapi.ResolvedSkillsSnapshot{}, f.err
	}
	return f.snap, nil
}

func TestAgentWorkerProfile_ProjectsSkillsByExactScope(t *testing.T) {
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{})
	fake := &agentWorkerFakeSkills{
		snap: skillsapi.ResolvedSkillsSnapshot{
			Scope: skillsapi.DefaultScopePlatform,
			Items: []skillsapi.ResolvedSkill{
				{
					SkillID:      "sk-def",
					Name:         "Default Skill",
					VersionLabel: "v2",
					Source:       skillsapi.ResolvedSourceDefault,
					Instructions: "Always be concise.",
				},
				{
					SkillID:      "sk-user",
					Name:         "User Skill",
					Source:       skillsapi.ResolvedSourceUser,
					Instructions: "Prefer storyboard shots.",
				},
			},
		},
	}
	handler, err := NewAgentWorkerPlatform(AgentWorkerPlatformDeps{
		ServiceToken: agentWorkerTestServiceToken, DelegationKey: agentWorkerTestDelegationKey, ApprovalKey: agentWorkerTestApprovalKey,
		Now: func() time.Time { return *env.clock }, ClockSkew: agentgateway.DefaultClockSkew,
		Catalog: env.catalog, Models: env.models, Owners: env.owners, Skills: fake,
		Journal: env.journal,
		VerifyControl: func(context.Context, string, string, AgentWorkerControlRef) error {
			return nil
		},
	})
	if err != nil {
		t.Fatalf("NewAgentWorkerPlatform: %v", err)
	}
	doProfile := func() *httptest.ResponseRecorder {
		payload, _ := json.Marshal(map[string]any{"owner_user_id": agentWorkerTestOwner, "scope": map[string]any{"type": "platform", "id": "self"}})
		req := httptest.NewRequest(http.MethodPost, agentgateway.PlatformBasePath+"/profile", bytes.NewReader(payload))
		for k, v := range env.headers(agentWorkerTestOwner) {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	rec := doProfile()
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if fake.lastScope != skillsapi.DefaultScopePlatform {
		t.Fatalf("resolved scope = %q, want %q", fake.lastScope, skillsapi.DefaultScopePlatform)
	}
	var got struct {
		ScopeEnabled bool `json:"scope_enabled"`
		Skills       []struct {
			ID           string `json:"id"`
			Name         string `json:"name"`
			Version      string `json:"version"`
			Source       string `json:"source"`
			Instructions string `json:"instructions"`
		} `json:"skills"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.ScopeEnabled || len(got.Skills) != 2 {
		t.Fatalf("got = %+v", got)
	}
	if got.Skills[0].ID != "sk-def" || got.Skills[0].Source != "default" || got.Skills[0].Version != "v2" || got.Skills[0].Instructions != "Always be concise." {
		t.Fatalf("skill[0] = %+v", got.Skills[0])
	}
	if got.Skills[1].ID != "sk-user" || got.Skills[1].Source != "user" {
		t.Fatalf("skill[1] = %+v", got.Skills[1])
	}

	// Resolver error fails closed with 503 unavailable.
	fake.err = errors.New("db down")
	errRec := doProfile()
	if errRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("resolver failure status=%d body=%s, want 503", errRec.Code, errRec.Body.String())
	}
}
