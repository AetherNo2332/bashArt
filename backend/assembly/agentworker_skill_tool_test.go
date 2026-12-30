package assembly

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"bashart/backend/capability/agentgateway"
	agentgatewayhttp "bashart/backend/capability/agentgateway/surface/http"
	skillsapi "bashart/backend/capability/skills/api"
	skillsagent "bashart/backend/capability/skills/surface/agent"
	"bashart/backend/foundation/toolapi"
	route "bashart/backend/foundation/toolcatalog"
)

// agentWorkerSkillCatalog builds the real Drama + skills provider catalog over
// the supplied skills reader and principal directory. Tests use it to exercise
// the production skill.file.read registration and invoke path.
func agentWorkerSkillCatalog(t *testing.T, reader skillsagent.Reader, principals skillsagent.PrincipalDirectory) *route.T {
	t.Helper()
	providers, err := newAgentToolProviders(agentWorkerFakeDramaReader{},
		withAgentSkillsProvider(reader, principals))
	if err != nil {
		t.Fatalf("newAgentToolProviders: %v", err)
	}
	catalog, err := route.New(route.Deps{Providers: providers})
	if err != nil {
		t.Fatalf("toolcatalog.New: %v", err)
	}
	return catalog
}

func agentWorkerSkillInvokeBody(owner, idemKey, scopeType, scopeID, skillID, path, pin string) map[string]any {
	body := agentWorkerInvokeBody(owner, idemKey, skillsagent.ToolFileRead)
	body["args"] = map[string]any{"skill_id": skillID, "path": path}
	body["scope"] = map[string]any{"type": scopeType, "id": scopeID}
	if pin != "" {
		body["skill_version_id"] = pin
	}
	return body
}

func TestAgentToolProviders_OfflineSchemaIncludesSkillFileReadAndStubsFailClosed(t *testing.T) {
	providers := AgentToolProviders()
	if len(providers) != 3 {
		t.Fatalf("AgentToolProviders() returned %d providers, want drama + skills + workbench", len(providers))
	}
	catalog, err := route.New(route.Deps{Providers: providers})
	if err != nil {
		t.Fatalf("offline catalog: %v", err)
	}
	names := make([]string, 0, len(catalog.Catalog()))
	for _, spec := range catalog.Catalog() {
		names = append(names, string(spec.Name))
	}
	wantNames := []string{"drama.episode.list", "drama.episode.read", "drama.shot.list", "drama.work.list", "skill.file.list", "skill.file.read", "workbench.generation.models", "workbench.generation.quote", "workbench.generation.status", "workbench.image.generate", "workbench.video.generate"}
	if !reflect.DeepEqual(names, wantNames) {
		t.Fatalf("offline catalog names = %v, want %v", names, wantNames)
	}
	spec, provider, err := catalog.Resolve(toolapi.Name(skillsagent.ToolFileRead), 1)
	if err != nil || provider == nil {
		t.Fatalf("resolve offline skill.file.read = (%+v, %v)", provider, err)
	}
	if spec.Write || spec.Approval != toolapi.ApprovalNone {
		t.Fatalf("offline skill.file.read spec write/approval = %v/%v", spec.Write, spec.Approval)
	}
	if !reflect.DeepEqual(spec.Scopes, []string{"platform", "canvas", "drama", "drama_episode", "home"}) {
		t.Fatalf("offline skill.file.read scopes = %v", spec.Scopes)
	}

	// The offline export renders the same spec through the shared exporter.
	body, count, err := ExportAgentToolSchema()
	if err != nil {
		t.Fatalf("ExportAgentToolSchema: %v", err)
	}
	if count != 11 {
		t.Fatalf("offline schema tool count = %d, want 11", count)
	}
	var decoded struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("decode offline schema: %v", err)
	}
	gotNames := make([]string, 0, len(decoded.Tools))
	for _, tool := range decoded.Tools {
		gotNames = append(gotNames, tool.Name)
	}
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Fatalf("offline schema tools = %v, want %v", gotNames, wantNames)
	}

	// Offline stubs are fail-closed for any real invocation.
	_, invokeErr := provider.Invoke(context.Background(), toolapi.Call{
		Name:       toolapi.Name(skillsagent.ToolFileRead),
		Run:        toolapi.RunRef{RunID: "run-1", LeaseID: "lease-1", Surface: "agent", ScopeID: "self"},
		Caller:     toolapi.PrincipalView{UserID: "alice"},
		Args:       json.RawMessage(`{"skill_id":"sk-1","path":"SKILL.md"}`),
		VersionPin: "ver-1",
	})
	if invokeErr == nil {
		t.Fatal("offline skill.file.read stub returned success")
	}

	// Options are validated; a partial skills wiring is rejected at startup.
	if _, err := newAgentToolProviders(agentWorkerFakeDramaReader{}, withAgentSkillsProvider(nil, newAgentWorkerTestOwners())); err == nil {
		t.Fatal("withAgentSkillsProvider(nil reader) succeeded")
	}
	if _, err := newAgentToolProviders(agentWorkerFakeDramaReader{}, withAgentSkillsProvider(&agentWorkerFakeSkills{}, nil)); err == nil {
		t.Fatal("withAgentSkillsProvider(nil principals) succeeded")
	}
	var typedNilSkills *agentWorkerFakeSkills
	if _, err := newAgentToolProviders(agentWorkerFakeDramaReader{}, withAgentSkillsProvider(typedNilSkills, newAgentWorkerTestOwners())); err == nil {
		t.Fatal("withAgentSkillsProvider(typed nil reader) succeeded")
	}
	// Without the option the registration path stays usable for drama-only
	// callers and exposes no implicit skill tool.
	legacy, err := newAgentToolProviders(agentWorkerFakeDramaReader{})
	if err != nil || len(legacy) != 1 {
		t.Fatalf("drama-only providers = (%d, %v), want 1 provider", len(legacy), err)
	}
}

func TestAgentWorkerTools_SkillFileReadInvokePinAndReplay(t *testing.T) {
	fake := &agentWorkerFakeSkills{
		snap: skillsapi.ResolvedSkillsSnapshot{
			Scope: skillsapi.DefaultScopePlatform,
			Items: []skillsapi.ResolvedSkill{{
				SkillID: "sk-1", Name: "Guide", Summary: "Always be concise.", VersionLabel: "v1", VersionID: "ver-1",
				EntryPath: "SKILL.md",
				Files:     []string{"refs/guide.md", "SKILL.md"}, Source: skillsapi.ResolvedSourceDefault,
				Instructions: "Full body must not be projected.",
			}},
		},
		files: skillsapi.SaveSkillFilesResult{
			SkillID: "sk-1", VersionID: "ver-1",
			Files: []skillsapi.SkillPackageFile{
				{Path: "SKILL.md", Content: "# 指南\nhello"},
				{Path: "refs/guide.md", Content: "甲乙丙丁"},
			},
		},
	}
	owners := newAgentWorkerTestOwners()
	catalog := agentWorkerSkillCatalog(t, fake, owners)
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{catalog: catalog, skills: fake})

	// Profile projects the resolved version_id and normalized file hint that
	// the worker later pins.
	wire := env.profile(agentWorkerTestOwner, "platform", "self")
	if !wire.ScopeEnabled || len(wire.Tools) != 2 || wire.Tools[0].Name != skillsagent.ToolFileList || wire.Tools[1].Name != skillsagent.ToolFileRead {
		t.Fatalf("platform profile tools = %+v scope_enabled=%v", wire.Tools, wire.ScopeEnabled)
	}
	var profileRaw struct {
		Skills []struct {
			ID        string   `json:"id"`
			Version   string   `json:"version"`
			VersionID string   `json:"version_id"`
			Summary   string   `json:"summary"`
			EntryPath string   `json:"entry_path"`
			Files     []string `json:"files"`
			Source    string   `json:"source"`
		} `json:"skills"`
	}
	profileRec := env.do(agentgateway.PlatformBasePath+"/profile", env.headers(agentWorkerTestOwner),
		map[string]any{"owner_user_id": agentWorkerTestOwner, "scope": map[string]any{"type": "platform", "id": "self"}})
	if err := json.Unmarshal(profileRec.Body.Bytes(), &profileRaw); err != nil {
		t.Fatalf("decode profile: %v", err)
	}
	if len(profileRaw.Skills) != 1 {
		t.Fatalf("profile skills = %+v, want 1", profileRaw.Skills)
	}
	skillView := profileRaw.Skills[0]
	if skillView.ID != "sk-1" || skillView.Version != "v1" || skillView.VersionID != "ver-1" ||
		skillView.Summary != "Always be concise." || skillView.EntryPath != "SKILL.md" ||
		!reflect.DeepEqual(skillView.Files, []string{"SKILL.md", "refs/guide.md"}) ||
		skillView.Source != "default" {
		t.Fatalf("profile skill view = %+v", skillView)
	}

	body := agentWorkerSkillInvokeBody(agentWorkerTestOwner, "op_skill_read", "platform", "self", "sk-1", "refs/guide.md", skillView.VersionID)
	rec := env.invoke(body)
	result := decodeAgentWorkerResult(t, rec)
	if result.Status != "ok" || len(result.Content) != 1 || result.Content[0].Kind != "json" {
		t.Fatalf("skill.file.read result = %+v body=%s", result, rec.Body.String())
	}
	var read skillsagent.FileReadResult
	if err := json.Unmarshal([]byte(result.Content[0].Text), &read); err != nil {
		t.Fatalf("decode skill.file.read payload %q: %v", result.Content[0].Text, err)
	}
	if read.SkillID != "sk-1" || read.VersionID != "ver-1" || read.Path != "refs/guide.md" ||
		read.Content != "甲乙丙丁" || read.TotalRunes != 4 || read.HasMore || read.Offset != 0 || read.Limit != skillsagent.DefaultReadLimit {
		t.Fatalf("skill.file.read payload = %+v", read)
	}
	if fake.fileCalls != 1 || fake.lastPrincipal.UserID != agentWorkerTestOwner ||
		fake.lastSkillID != "sk-1" || fake.lastVersionID != "ver-1" {
		t.Fatalf("skills reader calls=%d principal=%q skill=%q version=%q", fake.fileCalls, fake.lastPrincipal.UserID, fake.lastSkillID, fake.lastVersionID)
	}
	if env.provider.callCount() != 0 {
		t.Fatalf("stub provider was invoked %d times for real skill.file.read", env.provider.callCount())
	}

	// The journal request digest binds the pin (and the args exclude it).
	canonicalArgs, err := agentWorkerCanonicalArguments(json.RawMessage(`{"skill_id":"sk-1","path":"refs/guide.md"}`))
	if err != nil {
		t.Fatalf("canonical args: %v", err)
	}
	argsDigest, err := agentWorkerArgsDigest(canonicalArgs)
	if err != nil {
		t.Fatalf("args digest: %v", err)
	}
	wantDigest, err := agentWorkerOperationBindingDigest(agentWorkerOperationBinding{
		OwnerUserID: agentWorkerTestOwner, RunID: "run-1", OperationID: "batch-1:0",
		ToolName: skillsagent.ToolFileRead, ToolVersion: 1, ArgsDigest: argsDigest,
		SkillVersionID: "ver-1", Scope: agentWorkerScopeRef{Type: "platform", ID: "self"},
	})
	if err != nil {
		t.Fatalf("binding digest: %v", err)
	}
	var storedDigest string
	if err := env.db.QueryRow(`SELECT request_digest FROM agent_platform_operations WHERE owner_user_id = ? AND idem_key = ?`,
		agentWorkerTestOwner, "op_skill_read").Scan(&storedDigest); err != nil {
		t.Fatalf("read journal digest: %v", err)
	}
	if storedDigest != wantDigest {
		t.Fatalf("journal request_digest = %s, want pin-bound digest %s", storedDigest, wantDigest)
	}

	// Exact replay returns the stored result without a second reader call.
	replay := env.invoke(agentWorkerSkillInvokeBody(agentWorkerTestOwner, "op_skill_read", "platform", "self", "sk-1", "refs/guide.md", "ver-1"))
	if replay.Code != http.StatusOK {
		t.Fatalf("replay status=%d body=%s", replay.Code, replay.Body.String())
	}
	if got := decodeAgentWorkerResult(t, replay); got.Status != "ok" || len(got.Content) != 1 || got.Content[0].Text != result.Content[0].Text {
		t.Fatalf("replay result = %+v, want stored result", got)
	}
	if fake.fileCalls != 1 {
		t.Fatalf("replay re-read skills: calls=%d", fake.fileCalls)
	}

	// Same idem_key with a different pinned version is an idempotency conflict.
	conflict := env.invoke(agentWorkerSkillInvokeBody(agentWorkerTestOwner, "op_skill_read", "platform", "self", "sk-1", "refs/guide.md", "ver-2"))
	requireAgentWorkerError(t, conflict, http.StatusConflict, "idempotency_conflict")
	if fake.fileCalls != 1 || env.journalRowCount("op_skill_read") != 1 {
		t.Fatalf("pin conflict re-dispatched: reader=%d rows=%d", fake.fileCalls, env.journalRowCount("op_skill_read"))
	}

	// A new idem_key with the new pin resolves the new immutable version.
	fake.files.VersionID = "ver-2"
	fake.files.Files[1].Content = "戊己庚辛"
	second := env.invoke(agentWorkerSkillInvokeBody(agentWorkerTestOwner, "op_skill_read_v2", "platform", "self", "sk-1", "refs/guide.md", "ver-2"))
	secondResult := decodeAgentWorkerResult(t, second)
	if secondResult.Status != "ok" {
		t.Fatalf("v2 read result = %+v body=%s", secondResult, second.Body.String())
	}

	// skill.file.list also requires the trusted pin and returns rune counts.
	noPinList := agentWorkerInvokeBody(agentWorkerTestOwner, "op_skill_list_no_pin", skillsagent.ToolFileList)
	noPinList["args"] = map[string]any{"skill_id": "sk-1"}
	noPinList["scope"] = map[string]any{"type": "platform", "id": "self"}
	requireAgentWorkerError(t, env.invoke(noPinList), http.StatusBadRequest, "invalid")

	listBody := agentWorkerInvokeBody(agentWorkerTestOwner, "op_skill_list", skillsagent.ToolFileList)
	listBody["args"] = map[string]any{"skill_id": "sk-1", "prefix": "refs/"}
	listBody["scope"] = map[string]any{"type": "platform", "id": "self"}
	listBody["skill_version_id"] = "ver-2"
	listResult := decodeAgentWorkerResult(t, env.invoke(listBody))
	if listResult.Status != "ok" || len(listResult.Content) != 1 || listResult.Content[0].Kind != "json" {
		t.Fatalf("skill.file.list result = %+v", listResult)
	}
	var listed skillsagent.FileListResult
	if err := json.Unmarshal([]byte(listResult.Content[0].Text), &listed); err != nil {
		t.Fatalf("decode skill.file.list payload: %v", err)
	}
	if listed.TotalFiles != 1 || len(listed.Files) != 1 || listed.Files[0].Path != "refs/guide.md" || listed.Files[0].Runes != 4 {
		t.Fatalf("skill.file.list payload = %+v", listed)
	}
	var readV2 skillsagent.FileReadResult
	if err := json.Unmarshal([]byte(secondResult.Content[0].Text), &readV2); err != nil {
		t.Fatalf("decode v2 payload: %v", err)
	}
	if readV2.VersionID != "ver-2" || readV2.Content != "戊己庚辛" || fake.lastVersionID != "ver-2" {
		t.Fatalf("v2 payload = %+v last pin=%q", readV2, fake.lastVersionID)
	}
}

func TestAgentWorkerTools_SkillFileReadRequiresPinAndHardErrors(t *testing.T) {
	fake := &agentWorkerFakeSkills{files: skillsapi.SaveSkillFilesResult{
		SkillID: "sk-1", VersionID: "ver-1",
		Files: []skillsapi.SkillPackageFile{{Path: "SKILL.md", Content: "# ok"}},
	}}
	owners := newAgentWorkerTestOwners()
	catalog := agentWorkerSkillCatalog(t, fake, owners)
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{catalog: catalog, skills: fake})

	t.Run("missing_pin_fails_closed_before_provider_or_journal", func(t *testing.T) {
		body := agentWorkerSkillInvokeBody(agentWorkerTestOwner, "op_skill_nopin", "platform", "self", "sk-1", "SKILL.md", "")
		rec := env.invoke(body)
		requireAgentWorkerError(t, rec, http.StatusBadRequest, "invalid")
		if fake.fileCalls != 0 || env.journalRowCount("op_skill_nopin") != 0 {
			t.Fatalf("missing pin reached reader/journal: calls=%d rows=%d", fake.fileCalls, env.journalRowCount("op_skill_nopin"))
		}
		// An empty string pin is treated the same as an absent one.
		body["skill_version_id"] = "   "
		requireAgentWorkerError(t, env.invoke(body), http.StatusBadRequest, "invalid")
		if fake.fileCalls != 0 {
			t.Fatal("blank pin reached reader")
		}
		// Oversized or control-character pins are rejected as malformed.
		body["skill_version_id"] = strings.Repeat("v", agentWorkerMaxSkillVersionIDLength+1)
		requireAgentWorkerError(t, env.invoke(body), http.StatusBadRequest, "invalid")
		body["skill_version_id"] = "ver\n1"
		requireAgentWorkerError(t, env.invoke(body), http.StatusBadRequest, "invalid")
		if fake.fileCalls != 0 {
			t.Fatal("malformed pin reached reader")
		}
	})

	t.Run("owner_inactive_stays_hard_error", func(t *testing.T) {
		body := agentWorkerSkillInvokeBody("suspended", "op_skill_suspended", "platform", "self", "sk-1", "SKILL.md", "ver-1")
		requireAgentWorkerError(t, env.invoke(body), http.StatusForbidden, "owner_inactive")
		ghost := agentWorkerSkillInvokeBody("ghost", "op_skill_ghost", "platform", "self", "sk-1", "SKILL.md", "ver-1")
		requireAgentWorkerError(t, env.invoke(ghost), http.StatusForbidden, "owner_inactive")
		if fake.fileCalls != 0 {
			t.Fatal("inactive owner reached skill reader")
		}
	})

	t.Run("lease_lost_stays_hard_error", func(t *testing.T) {
		originalVerify := env.verifyControl
		defer func() { env.verifyControl = originalVerify }()
		env.verifyControl = func(context.Context, string, string, agentWorkerScopeRef, AgentWorkerControlRef) error {
			return errors.New("stale control lease")
		}
		body := agentWorkerSkillInvokeBody(agentWorkerTestOwner, "op_skill_lease", "platform", "self", "sk-1", "SKILL.md", "ver-1")
		rec := env.invoke(body)
		requireAgentWorkerError(t, rec, http.StatusConflict, "lease_lost")
		if fake.fileCalls != 0 || env.journalRowCount("op_skill_lease") != 0 {
			t.Fatalf("lease failure reached reader/journal: calls=%d", fake.fileCalls)
		}
		env.verifyControl = func(context.Context, string, string, agentWorkerScopeRef, AgentWorkerControlRef) error {
			return agentgatewayhttp.NewPlatformError(http.StatusForbidden, "owner_inactive", "owner is not active", false)
		}
		requireAgentWorkerError(t, env.invoke(body), http.StatusForbidden, "owner_inactive")
		if fake.fileCalls != 0 {
			t.Fatal("control owner_inactive reached skill reader")
		}
	})

	t.Run("invalid_scope_and_cross_scope_rejected", func(t *testing.T) {
		// The platform scope is the owner's own workspace only.
		body := agentWorkerSkillInvokeBody(agentWorkerTestOwner, "op_skill_platform_other", "platform", "other", "sk-1", "SKILL.md", "ver-1")
		requireAgentWorkerError(t, env.invoke(body), http.StatusForbidden, "scope_not_enabled")
		// asset is not declared by skill.file.read.
		body = agentWorkerSkillInvokeBody(agentWorkerTestOwner, "op_skill_asset", "asset", "asset-1", "sk-1", "SKILL.md", "ver-1")
		requireAgentWorkerError(t, env.invoke(body), http.StatusForbidden, "scope_not_enabled")
		// Unknown scope type.
		body = agentWorkerSkillInvokeBody(agentWorkerTestOwner, "op_skill_unknown", "workbench", "wb-1", "sk-1", "SKILL.md", "ver-1")
		requireAgentWorkerError(t, env.invoke(body), http.StatusForbidden, "scope_not_enabled")
		if fake.fileCalls != 0 {
			t.Fatal("rejected scope reached skill reader")
		}
	})

	t.Run("skill_read_failures_are_business_errors_not_platform_errors", func(t *testing.T) {
		reader := &agentWorkerFakeSkills{filesErr: skillsapi.ErrNotFound}
		readerOwners := newAgentWorkerTestOwners()
		readerEnv := newAgentWorkerTestEnv(t, agentWorkerTestConfig{catalog: agentWorkerSkillCatalog(t, reader, readerOwners)})
		body := agentWorkerSkillInvokeBody(agentWorkerTestOwner, "op_skill_missing", "canvas", "canvas-1", "sk-ghost", "SKILL.md", "ver-1")
		rec := readerEnv.invoke(body)
		if rec.Code != http.StatusOK {
			t.Fatalf("missing skill status = %d, want 200 business error; body=%s", rec.Code, rec.Body.String())
		}
		result := decodeAgentWorkerResult(t, rec)
		if result.Status != "error" || result.Error == nil || result.Error.Class != "invalid" {
			t.Fatalf("missing skill result = %+v, want business invalid error", result)
		}
		if strings.Contains(result.Error.Message, "sk-ghost") || strings.Contains(result.Error.Message, "SKILL.md") {
			t.Fatalf("missing skill error leaked target details: %q", result.Error.Message)
		}
		if reader.fileCalls != 1 {
			t.Fatalf("reader calls = %d, want 1", reader.fileCalls)
		}
	})
}

func TestAgentWorkerTools_ExplicitScopesAndPlatformReadOnlyInvoke(t *testing.T) {
	specs := []toolapi.Spec{
		{Name: "test.platform.read", Version: 1, Surfaces: []string{"agent"}, Scopes: []string{"platform"},
			InputSchema: agentWorkerTestEmptySchema(), Write: false, Approval: toolapi.ApprovalNone, Cost: toolapi.CostHint{Unit: "none"}},
		{Name: "test.platform.write", Version: 1, Surfaces: []string{"agent"}, Scopes: []string{"platform"},
			InputSchema: agentWorkerTestEmptySchema(), Write: true, Approval: toolapi.ApprovalAlways, Cost: toolapi.CostHint{Unit: "none"}},
		{Name: "test.noscope.read", Version: 1, Surfaces: []string{"agent"},
			InputSchema: agentWorkerTestEmptySchema(), Write: false, Approval: toolapi.ApprovalNone, Cost: toolapi.CostHint{Unit: "none"}},
		{Name: "test.canvas.read", Version: 1, Surfaces: []string{"agent"}, Scopes: []string{"canvas"},
			InputSchema: agentWorkerTestEmptySchema(), Write: false, Approval: toolapi.ApprovalNone, Cost: toolapi.CostHint{Unit: "none"}},
		{Name: "test.drama.only", Version: 1, Surfaces: []string{"agent"}, Scopes: []string{"drama"},
			InputSchema: agentWorkerTestEmptySchema(), Write: false, Approval: toolapi.ApprovalNone, Cost: toolapi.CostHint{Unit: "none"}},
		{Name: "test.episode.only", Version: 1, Surfaces: []string{"agent"}, Scopes: []string{"drama_episode"},
			InputSchema: agentWorkerTestEmptySchema(), Write: false, Approval: toolapi.ApprovalNone, Cost: toolapi.CostHint{Unit: "none"}},
		{Name: "test.both.read", Version: 1, Surfaces: []string{"agent"}, Scopes: []string{"drama", "drama_episode"},
			InputSchema: agentWorkerTestEmptySchema(), Write: false, Approval: toolapi.ApprovalNone, Cost: toolapi.CostHint{Unit: "none"}},
	}
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{toolSpecs: specs})
	invoke := func(idemKey, toolName, scopeType, scopeID string) map[string]any {
		body := agentWorkerInvokeBody(agentWorkerTestOwner, idemKey, toolName)
		body["args"] = map[string]any{}
		body["scope"] = map[string]any{"type": scopeType, "id": scopeID}
		return body
	}
	profileCases := []struct {
		name      string
		scopeType string
		scopeID   string
		enabled   bool
		wantTools []string
	}{
		{"platform_self", "platform", "self", true, []string{"test.platform.read"}},
		{"platform_other", "platform", "other", false, nil},
		{"canvas", "canvas", "canvas-1", true, []string{"test.canvas.read"}},
		{"drama", "drama", "work-1", true, []string{"test.both.read", "test.drama.only"}},
		{"drama_episode", "drama_episode", "ep-1", true, []string{"test.both.read", "test.episode.only"}},
		{"asset", "asset", "asset-1", true, nil},
		{"unknown", "workbench", "wb-1", false, nil},
	}
	for _, tc := range profileCases {
		t.Run("profile_"+tc.name, func(t *testing.T) {
			wire := env.profile(agentWorkerTestOwner, tc.scopeType, tc.scopeID)
			if wire.ScopeEnabled != tc.enabled {
				t.Fatalf("scope_enabled = %v, want %v", wire.ScopeEnabled, tc.enabled)
			}
			got := make([]string, 0, len(wire.Tools))
			for _, tool := range wire.Tools {
				got = append(got, tool.Name)
			}
			if len(got) != len(tc.wantTools) || (len(got) > 0 && !reflect.DeepEqual(got, tc.wantTools)) {
				t.Fatalf("tools = %v, want %v", got, tc.wantTools)
			}
		})
	}

	// Allowed invoke paths, each proving the explicit scope and target kind.
	allowed := []struct {
		idemKey, tool, scopeType, scopeID, wantKind string
	}{
		{"op_explicit_platform", "test.platform.read", "platform", "self", "user"},
		{"op_explicit_canvas", "test.canvas.read", "canvas", "canvas-1", "canvas"},
		{"op_explicit_drama", "test.drama.only", "drama", "work-1", "drama"},
		{"op_explicit_both", "test.both.read", "drama_episode", "ep-1", "drama"},
		{"op_explicit_episode", "test.episode.only", "drama_episode", "ep-1", "drama"},
	}
	for _, tc := range allowed {
		t.Run("invoke_"+tc.idemKey, func(t *testing.T) {
			before := env.provider.callCount()
			callsBefore := len(env.owners.authorizedCalls())
			rec := env.invoke(invoke(tc.idemKey, tc.tool, tc.scopeType, tc.scopeID))
			if rec.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			if result := decodeAgentWorkerResult(t, rec); result.Status != "ok" {
				t.Fatalf("result = %+v", result)
			}
			if env.provider.callCount() != before+1 {
				t.Fatalf("provider calls = %d, want %d", env.provider.callCount(), before+1)
			}
			calls := env.owners.authorizedCalls()
			if len(calls) != callsBefore+1 {
				t.Fatalf("authorize calls = %d, want %d", len(calls), callsBefore+1)
			}
			last := calls[len(calls)-1]
			if last.Kind != tc.wantKind || last.Capability != "read" || len(last.Owners) != 1 || last.Owners[0] != agentWorkerTestOwner {
				t.Fatalf("authorize request = %+v, want kind=%s read owner self", last, tc.wantKind)
			}
		})
	}

	// Rejected invoke paths: same explicit scope + platform readonly rules.
	rejected := []struct {
		name, tool, scopeType, scopeID string
	}{
		{"platform_write_tool", "test.platform.write", "platform", "self"},
		{"platform_other_scope", "test.platform.read", "platform", "other"},
		{"platform_no_scope_tool", "test.noscope.read", "platform", "self"},
		{"platform_canvas_tool", "test.canvas.read", "platform", "self"},
		{"no_scope_tool_canvas", "test.noscope.read", "canvas", "canvas-1"},
		{"no_scope_tool_drama", "test.noscope.read", "drama", "work-1"},
		{"drama_episode_no_implicit_drama", "test.drama.only", "drama_episode", "ep-1"},
		{"drama_no_implicit_episode", "test.episode.only", "drama", "work-1"},
		{"canvas_tool_under_drama", "test.canvas.read", "drama", "work-1"},
		{"platform_tool_under_canvas", "test.platform.read", "canvas", "canvas-1"},
		{"asset_tool_absent", "test.canvas.read", "asset", "asset-1"},
		{"unknown_scope_type", "test.drama.only", "workbench", "wb-1"},
	}
	for _, tc := range rejected {
		t.Run("reject_"+tc.name, func(t *testing.T) {
			before := env.provider.callCount()
			idemKey := "op_reject_" + tc.name
			body := invoke(idemKey, tc.tool, tc.scopeType, tc.scopeID)
			requireAgentWorkerError(t, env.invoke(body), http.StatusForbidden, "scope_not_enabled")
			if env.provider.callCount() != before || env.journalRowCount(idemKey) != 0 {
				t.Fatalf("%s reached provider or journal", tc.name)
			}
		})
	}
}
