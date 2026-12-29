package assembly

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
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

	fileCalls     int
	lastPrincipal identityapi.Principal
	lastSkillID   string
	lastVersionID string
	files         skillsapi.SaveSkillFilesResult
	filesErr      error
}

func (f *agentWorkerFakeSkills) ResolveSkills(_ context.Context, _ identityapi.Principal, scope string) (skillsapi.ResolvedSkillsSnapshot, error) {
	f.lastScope = scope
	if f.err != nil {
		return skillsapi.ResolvedSkillsSnapshot{}, f.err
	}
	return f.snap, nil
}

// ReadSkillVersionFiles makes the fake satisfy the skills-owned skill.file.read
// reader seam as well, so the same fake can drive /profile and /tools/invoke.
func (f *agentWorkerFakeSkills) ReadSkillVersionFiles(_ context.Context, principal identityapi.Principal, skillID, versionID string) (skillsapi.SaveSkillFilesResult, error) {
	f.fileCalls++
	f.lastPrincipal = principal
	f.lastSkillID = skillID
	f.lastVersionID = versionID
	if f.filesErr != nil {
		return skillsapi.SaveSkillFilesResult{}, f.filesErr
	}
	return f.files, nil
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
					Summary:      "Always be concise.",
					VersionLabel: "v2",
					VersionID:    "ver-def",
					EntryPath:    "SKILL.md",
					Files:        []string{"refs/b.md", "SKILL.md", "refs/a.md", "SKILL.md"},
					Source:       skillsapi.ResolvedSourceDefault,
					Instructions: "Full default skill body must not be projected.",
				},
				{
					SkillID:      "sk-user",
					Name:         "User Skill",
					Summary:      "Prefer storyboard shots.",
					VersionID:    "ver-user",
					EntryPath:    "SKILL.md",
					Source:       skillsapi.ResolvedSourceUser,
					Instructions: "Full user skill body must not be projected.",
				},
			},
		},
	}
	handler, err := NewAgentWorkerPlatform(AgentWorkerPlatformDeps{
		ServiceToken: agentWorkerTestServiceToken, DelegationKey: agentWorkerTestDelegationKey, ApprovalKey: agentWorkerTestApprovalKey,
		Now: func() time.Time { return *env.clock }, ClockSkew: agentgateway.DefaultClockSkew,
		Catalog: env.catalog, Models: env.models, Owners: env.owners, Skills: fake,
		Journal: env.journal,
		VerifyControl: func(context.Context, string, string, agentWorkerScopeRef, AgentWorkerControlRef) error {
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
			ID        string   `json:"id"`
			Name      string   `json:"name"`
			Version   string   `json:"version"`
			VersionID string   `json:"version_id"`
			Summary   string   `json:"summary"`
			EntryPath string   `json:"entry_path"`
			Files     []string `json:"files"`
			Source    string   `json:"source"`
		} `json:"skills"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.ScopeEnabled || len(got.Skills) != 2 {
		t.Fatalf("got = %+v", got)
	}
	if got.Skills[0].ID != "sk-def" || got.Skills[0].Source != "default" || got.Skills[0].Version != "v2" ||
		got.Skills[0].VersionID != "ver-def" || got.Skills[0].Summary != "Always be concise." || got.Skills[0].EntryPath != "SKILL.md" {
		t.Fatalf("skill[0] = %+v", got.Skills[0])
	}
	if want := []string{"SKILL.md", "refs/a.md", "refs/b.md"}; !reflect.DeepEqual(got.Skills[0].Files, want) {
		t.Fatalf("skill[0] files = %v, want sorted unique %v", got.Skills[0].Files, want)
	}
	if got.Skills[1].ID != "sk-user" || got.Skills[1].Source != "user" || got.Skills[1].VersionID != "ver-user" ||
		got.Skills[1].Summary != "Prefer storyboard shots." || got.Skills[1].EntryPath != "SKILL.md" {
		t.Fatalf("skill[1] = %+v", got.Skills[1])
	}
	if got.Skills[1].Files == nil || len(got.Skills[1].Files) != 0 {
		t.Fatalf("skill[1] files = %#v, want empty non-nil array", got.Skills[1].Files)
	}
	var raw struct {
		Skills []map[string]json.RawMessage `json:"skills"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if string(raw.Skills[1]["files"]) != "[]" {
		t.Fatalf("skill[1] files JSON = %s, want []", raw.Skills[1]["files"])
	}
	if _, ok := raw.Skills[0]["version_id"]; !ok {
		t.Fatalf("skill[0] response is missing version_id: %s", rec.Body.String())
	}
	if _, ok := raw.Skills[0]["instructions"]; ok {
		t.Fatalf("skill[0] response must not inline full instructions: %s", rec.Body.String())
	}
	if _, ok := raw.Skills[1]["instructions"]; ok {
		t.Fatalf("skill[1] response must not inline full instructions: %s", rec.Body.String())
	}
	if string(raw.Skills[1]["summary"]) != `"Prefer storyboard shots."` || string(raw.Skills[1]["entry_path"]) != `"SKILL.md"` {
		t.Fatalf("skill[1] missing summary/entry_path: %s", rec.Body.String())
	}

	// Resolver error fails closed with 503 unavailable.
	fake.err = errors.New("db down")
	errRec := doProfile()
	if errRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("resolver failure status=%d body=%s, want 503", errRec.Code, errRec.Body.String())
	}
}

func TestAgentWorkerProfile_SkillsResolvePerRequestedScope(t *testing.T) {
	cases := []struct {
		name      string
		scopeType string
		scopeID   string
		wantScope string
		enabled   bool
	}{
		{"platform_self", "platform", "self", skillsapi.DefaultScopePlatform, true},
		{"canvas", "canvas", "canvas-1", skillsapi.DefaultScopeCanvas, true},
		{"drama", "drama", "work-1", skillsapi.DefaultScopeDrama, true},
		{"drama_episode", "drama_episode", "episode-1", skillsapi.DefaultScopeDrama, true},
		{"asset", "asset", "asset-1", skillsapi.DefaultScopeGlobal, true},
		{"unknown_scope", "workbench", "wb-1", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{})
			fake := &agentWorkerFakeSkills{snap: skillsapi.ResolvedSkillsSnapshot{Scope: tc.wantScope}}
			handler, err := NewAgentWorkerPlatform(AgentWorkerPlatformDeps{
				ServiceToken: agentWorkerTestServiceToken, DelegationKey: agentWorkerTestDelegationKey, ApprovalKey: agentWorkerTestApprovalKey,
				Now: func() time.Time { return *env.clock }, ClockSkew: agentgateway.DefaultClockSkew,
				Catalog: env.catalog, Models: env.models, Owners: env.owners, Skills: fake,
				Journal:       env.journal,
				VerifyControl: func(context.Context, string, string, agentWorkerScopeRef, AgentWorkerControlRef) error { return nil },
			})
			if err != nil {
				t.Fatalf("NewAgentWorkerPlatform: %v", err)
			}
			payload, _ := json.Marshal(map[string]any{"owner_user_id": agentWorkerTestOwner, "scope": map[string]any{"type": tc.scopeType, "id": tc.scopeID}})
			req := httptest.NewRequest(http.MethodPost, agentgateway.PlatformBasePath+"/profile", bytes.NewReader(payload))
			for k, v := range env.headers(agentWorkerTestOwner) {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			var got struct {
				ScopeEnabled bool `json:"scope_enabled"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.ScopeEnabled != tc.enabled {
				t.Fatalf("scope_enabled = %v, want %v", got.ScopeEnabled, tc.enabled)
			}
			if tc.enabled {
				if fake.lastScope != tc.wantScope {
					t.Fatalf("resolved skills scope = %q, want %q", fake.lastScope, tc.wantScope)
				}
			} else if fake.lastScope != "" {
				t.Fatalf("disabled scope resolved skills with %q", fake.lastScope)
			}
		})
	}
}
