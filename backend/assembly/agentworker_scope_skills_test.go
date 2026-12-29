package assembly

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"bashart/backend/capability/agentgateway"
	skillsapi "bashart/backend/capability/skills/api"
	skillsagent "bashart/backend/capability/skills/surface/agent"
	agentcontextapi "bashart/backend/foundation/turncontext"
	dramaagent "bashart/backend/modules/drama/surface/agent"
)

// TestAgentWorkerScopeSkills_ProfileAndFileReadAcrossBusinessScopes proves the
// canvas / drama work / drama episode Agent wiring end to end at the platform
// boundary: the profile resolves skills through the skills capability with the
// existing scope mapping (platform -> platform, canvas -> canvas, drama ->
// drama, drama_episode -> drama defaults), exposes the explicitly-scoped drama
// tools for both drama scopes, and lets skill.file.read be invoked with the
// trusted version pin under each business scope.
func TestAgentWorkerScopeSkills_ProfileAndFileReadAcrossBusinessScopes(t *testing.T) {
	fake := &agentWorkerFakeSkills{
		snap: skillsapi.ResolvedSkillsSnapshot{
			Scope: skillsapi.DefaultScopeDrama,
			Items: []skillsapi.ResolvedSkill{{
				SkillID: "sk-drama", Name: "Drama Guide", Summary: "Use the drama shot guide.", VersionLabel: "v1", VersionID: "ver-drama",
				EntryPath: "SKILL.md",
				Files:     []string{"SKILL.md", "refs/shots.md"}, Source: skillsapi.ResolvedSourceDefault,
				Instructions: "Full body must not be projected.",
			}},
		},
		files: skillsapi.SaveSkillFilesResult{
			SkillID: "sk-drama", VersionID: "ver-drama",
			Files: []skillsapi.SkillPackageFile{
				{Path: "SKILL.md", Content: "# Drama Guide"},
				{Path: "refs/shots.md", Content: "镜头参考"},
			},
		},
	}
	owners := newAgentWorkerTestOwners()
	catalog := agentWorkerSkillCatalog(t, fake, owners)
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{catalog: catalog, skills: fake})

	dramaTools := []string{"drama.episode.list", "drama.episode.read", "drama.shot.list", "drama.work.list"}
	profileCases := []struct {
		name          string
		scopeType     string
		scopeID       string
		wantSkillView string
		wantDrama     bool
	}{
		{"platform", "platform", "self", skillsapi.DefaultScopePlatform, false},
		{"canvas", "canvas", "canvas-1", skillsapi.DefaultScopeCanvas, false},
		{"drama", "drama", "work-1", skillsapi.DefaultScopeDrama, true},
		{"drama_episode", "drama_episode", "episode-1", skillsapi.DefaultScopeDrama, true},
	}
	for _, tc := range profileCases {
		t.Run("profile_"+tc.name, func(t *testing.T) {
			fake.lastScope = ""
			rec := env.do(agentgateway.PlatformBasePath+"/profile", env.headers(agentWorkerTestOwner),
				map[string]any{"owner_user_id": agentWorkerTestOwner, "scope": map[string]any{"type": tc.scopeType, "id": tc.scopeID}})
			if rec.Code != http.StatusOK {
				t.Fatalf("profile status=%d body=%s", rec.Code, rec.Body.String())
			}
			if fake.lastScope != tc.wantSkillView {
				t.Fatalf("skills resolve scope = %q, want %q", fake.lastScope, tc.wantSkillView)
			}
			var wire struct {
				ScopeEnabled bool `json:"scope_enabled"`
				Tools        []struct {
					Name   string   `json:"name"`
					Scopes []string `json:"scopes"`
				} `json:"tools"`
				Skills []struct {
					ID        string   `json:"id"`
					VersionID string   `json:"version_id"`
					Summary   string   `json:"summary"`
					EntryPath string   `json:"entry_path"`
					Files     []string `json:"files"`
					Source    string   `json:"source"`
				} `json:"skills"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &wire); err != nil {
				t.Fatalf("decode profile: %v", err)
			}
			if !wire.ScopeEnabled {
				t.Fatal("scope_enabled = false, want true")
			}
			toolNames := make([]string, 0, len(wire.Tools))
			for _, tool := range wire.Tools {
				toolNames = append(toolNames, tool.Name)
				// Every disclosed tool must declare the requested scope explicitly.
				found := false
				for _, scope := range tool.Scopes {
					if scope == tc.scopeType {
						found = true
					}
				}
				if !found {
					t.Fatalf("tool %s scopes %v omit requested scope %q", tool.Name, tool.Scopes, tc.scopeType)
				}
			}
			wantTools := []string{skillsagent.ToolFileList, skillsagent.ToolFileRead}
			if tc.wantDrama {
				wantTools = append(append([]string{}, dramaTools...), skillsagent.ToolFileList, skillsagent.ToolFileRead)
			}
			if !reflect.DeepEqual(toolNames, wantTools) {
				t.Fatalf("profile tools = %v, want %v", toolNames, wantTools)
			}
			if len(wire.Skills) != 1 {
				t.Fatalf("profile skills = %+v, want the resolved drama default skill", wire.Skills)
			}
			got := wire.Skills[0]
			if got.ID != "sk-drama" || got.VersionID != "ver-drama" || got.Source != "default" ||
				got.Summary != "Use the drama shot guide." || got.EntryPath != "SKILL.md" ||
				!reflect.DeepEqual(got.Files, []string{"SKILL.md", "refs/shots.md"}) {
				t.Fatalf("profile skill view = %+v", got)
			}
		})
	}

	// skill.file.read is invocable under each business scope with the trusted
	// version pin; the pinned version is what the skills reader receives.
	invokeCases := []struct {
		name      string
		scopeType string
		scopeID   string
	}{
		{"canvas", "canvas", "canvas-1"},
		{"drama", "drama", "work-1"},
		{"drama_episode", "drama_episode", "episode-1"},
	}
	for _, tc := range invokeCases {
		t.Run("invoke_"+tc.name, func(t *testing.T) {
			before := fake.fileCalls
			body := agentWorkerSkillInvokeBody(agentWorkerTestOwner, "op_scope_skill_"+tc.name,
				tc.scopeType, tc.scopeID, "sk-drama", "refs/shots.md", "ver-drama")
			rec := env.invoke(body)
			result := decodeAgentWorkerResult(t, rec)
			if result.Status != "ok" || len(result.Content) != 1 || result.Content[0].Kind != "json" {
				t.Fatalf("skill.file.read under %s = %+v body=%s", tc.scopeType, result, rec.Body.String())
			}
			var read skillsagent.FileReadResult
			if err := json.Unmarshal([]byte(result.Content[0].Text), &read); err != nil {
				t.Fatalf("decode skill.file.read payload %q: %v", result.Content[0].Text, err)
			}
			if read.SkillID != "sk-drama" || read.VersionID != "ver-drama" || read.Path != "refs/shots.md" || read.Content != "镜头参考" {
				t.Fatalf("skill.file.read payload under %s = %+v", tc.scopeType, read)
			}
			if fake.fileCalls != before+1 || fake.lastSkillID != "sk-drama" || fake.lastVersionID != "ver-drama" {
				t.Fatalf("skills reader calls=%d skill=%q version=%q under %s",
					fake.fileCalls, fake.lastSkillID, fake.lastVersionID, tc.scopeType)
			}
			if fake.lastPrincipal.UserID != agentWorkerTestOwner {
				t.Fatalf("skills reader principal = %q, want trusted owner %q", fake.lastPrincipal.UserID, agentWorkerTestOwner)
			}
		})
	}

	// A work-scoped-only tool never leaks into an episode session (no implicit
	// drama -> drama_episode widening), and skill.file.read still requires a pin.
	if _, err := newAgentToolProviders(agentWorkerFakeDramaReader{}); err != nil {
		t.Fatalf("drama-only registration: %v", err)
	}
	t.Run("invoke_drama_episode_without_pin_rejected", func(t *testing.T) {
		before := fake.fileCalls
		body := agentWorkerSkillInvokeBody(agentWorkerTestOwner, "op_scope_skill_no_pin",
			"drama_episode", "episode-1", "sk-drama", "refs/shots.md", "")
		requireAgentWorkerError(t, env.invoke(body), http.StatusBadRequest, "invalid")
		if fake.fileCalls != before {
			t.Fatal("missing pin reached the skills reader")
		}
	})
}

// TestAgentWorkerContextFetch_DramaEpisodeScopeWithWorkLocator mirrors the
// drama episode panel's send wire shape: scope=drama_episode/<episodeId> with a
// fixed work locator selection {kind:"drama", ref: workId}. The real Drama
// context provider must resolve both locators to produce a fragment; without
// the work locator it stays silent (no guessed work id).
func TestAgentWorkerContextFetch_DramaEpisodeScopeWithWorkLocator(t *testing.T) {
	dramaContext, err := dramaagent.NewContextProvider(agentWorkerFakeDramaReader{})
	if err != nil {
		t.Fatalf("drama context provider: %v", err)
	}
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{contextProviders: []agentcontextapi.Provider{dramaContext}})

	selections := []map[string]any{{"id": "drama:work-7", "kind": "drama", "ref": "work-7"}}
	wire := env.contextFetch(agentWorkerTestOwner,
		agentWorkerContextBody(agentWorkerTestOwner, "drama_episode", "episode-9", selections))
	if len(wire.Providers) != 1 || wire.Providers[0].Name != dramaagent.ContextProviderName {
		t.Fatalf("providers = %+v, want the drama context provider", wire.Providers)
	}
	if string(wire.Providers[0].Error) != "null" {
		t.Fatalf("drama episode context error = %s, want null", wire.Providers[0].Error)
	}
	if fragments := wire.fragmentsFor(t, 0); len(fragments) != 1 || fragments[0].Provider != dramaagent.ContextProviderName {
		t.Fatalf("drama episode fragments = %+v, want one fragment", fragments)
	}

	// Episode scope alone carries only the episode id; the provider must not
	// invent the missing work locator.
	withoutWork := env.contextFetch(agentWorkerTestOwner,
		agentWorkerContextBody(agentWorkerTestOwner, "drama_episode", "episode-9", nil))
	if fragments := withoutWork.fragmentsFor(t, 0); len(fragments) != 0 {
		t.Fatalf("episode scope without work locator fabricated fragments: %+v", fragments)
	}
}
