package assembly_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"bashart/backend/assembly"
	"bashart/backend/capability/agent/store"
	"bashart/backend/capability/agent/surface/workerhttp"
	agentcontextapi "bashart/backend/capability/agentcontext/api"
	"bashart/backend/foundation/toolapi"
	critiqueapi "bashart/backend/modules/critique/api"
	critiquereport "bashart/backend/modules/critique/report"
	critiquestore "bashart/backend/modules/critique/store"
	critiqueagent "bashart/backend/modules/critique/surface/agent"
	dramaapi "bashart/backend/modules/drama/api"
	dramaagent "bashart/backend/modules/drama/surface/agent"
)

// contextPlatformInner captures the decorated model request and never calls an
// upstream. It is the fake model-step port beneath the real context decorator.
type contextPlatformInner struct {
	mu     sync.Mutex
	calls  int
	inputs []workerhttp.ModelStepInput
}

func (i *contextPlatformInner) ModelStep(_ context.Context, in workerhttp.ModelStepInput) (workerhttp.ModelStepOutput, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.calls++
	i.inputs = append(i.inputs, in)
	return workerhttp.ModelStepOutput{StepID: in.StepID, Text: "settled", StopReason: "stop"}, nil
}

func (i *contextPlatformInner) snapshot() (int, []workerhttp.ModelStepInput) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.calls, append([]workerhttp.ModelStepInput(nil), i.inputs...)
}

// contextPlatformRequiredProvider is a scripted required provider appended to
// the real platform providers to prove a required context failure stops the
// step before the inner model runner.
type contextPlatformRequiredProvider struct {
	name      string
	fragments []agentcontextapi.Fragment
}

func (p *contextPlatformRequiredProvider) Name() string { return p.name }
func (p *contextPlatformRequiredProvider) Requirement() agentcontextapi.Requirement {
	return agentcontextapi.Required
}
func (p *contextPlatformRequiredProvider) Fetch(context.Context, agentcontextapi.Turn) ([]agentcontextapi.Fragment, error) {
	return p.fragments, nil
}

func setContextPlatformDrama(t *testing.T, g *platformTestGraph, enabled bool) {
	t.Helper()
	setting, ok, err := g.graph.Slice1.Policy.Get(g.ctx, dramaapi.FeatureDramaEnabled)
	if err != nil || !ok {
		t.Fatalf("drama.enabled policy row: ok=%v err=%v", ok, err)
	}
	raw := json.RawMessage(`false`)
	if enabled {
		raw = json.RawMessage(`true`)
	}
	if _, err := g.graph.Slice1.Policy.Set(g.ctx, g.admin.UserID, dramaapi.FeatureDramaEnabled, raw, setting.Revision); err != nil {
		t.Fatalf("set drama.enabled=%v: %v", enabled, err)
	}
}

func seedContextPlatformDramaWork(t *testing.T, g *platformTestGraph, title, chapterTitle, content string) (dramaapi.Work, dramaapi.Episode) {
	t.Helper()
	caller := dramaapi.Caller{UserID: g.user.UserID}
	work, err := g.graph.Drama.CreateWork(g.ctx, caller, dramaapi.CreateWorkRequest{
		Title: title, Mode: dramaapi.ModeAuto, Concurrency: 2,
	})
	if err != nil {
		t.Fatalf("create drama work: %v", err)
	}
	imported, err := g.graph.Drama.ImportChapters(g.ctx, caller, dramaapi.ImportChaptersRequest{
		WorkID: work.ID, Revision: work.Revision,
		Chapters: []dramaapi.ChapterInput{{Title: chapterTitle, Content: content}},
	})
	if err != nil {
		t.Fatalf("import drama chapters: %v", err)
	}
	if _, err := g.graph.Drama.AutoSplitEpisodes(g.ctx, caller, dramaapi.AutoSplitRequest{WorkID: imported.Work.ID}); err != nil {
		t.Fatalf("split drama episodes: %v", err)
	}
	episodes, err := g.graph.Drama.ListEpisodes(g.ctx, caller, imported.Work.ID)
	if err != nil || len(episodes) == 0 {
		t.Fatalf("list drama episodes: episodes=%d err=%v", len(episodes), err)
	}
	return imported.Work, episodes[0]
}

// seedContextPlatformCritiqueReport stores a real current Critique report
// through the critique store and returns its source asset and report ids.
func seedContextPlatformCritiqueReport(t *testing.T, g *platformTestGraph, assetTitle, overall string) (string, string) {
	t.Helper()
	userID := g.user.UserID
	asset, err := g.graph.Slice1.Assets.Create(g.ctx, userID, "", assetTitle, "image")
	if err != nil {
		t.Fatalf("create critique source asset: %v", err)
	}
	payload, err := critiquereport.Marshal(critiqueapi.ReportPayload{
		SchemaVersion: critiqueapi.ReportSchemaV1, RubricVersion: "critique-rubric/v1",
		Reviews: []critiqueapi.DimensionReview{{Dimension: "composition", Verdict: critiqueapi.VerdictPass, Summary: "clean composition"}},
		Summary: critiqueapi.ReportSummary{Verdict: "pass", Overall: overall},
	})
	if err != nil {
		t.Fatalf("marshal critique report: %v", err)
	}
	critiqueStore, err := critiquestore.New(critiquestore.Deps{
		DB: critiquestore.WrapSQL(g.db), Dialect: critiquestore.SQLite, Now: g.clock.Now,
	})
	if err != nil {
		t.Fatalf("critique store: %v", err)
	}
	reportID := "rep_agent_ctx_" + asset.ID
	if _, err := critiqueStore.AppendReportVersion(g.ctx, critiqueapi.CritiqueReport{
		ID: reportID, OwnerUserID: userID,
		Source: critiqueapi.SourceRef{
			Scope:    critiqueapi.ScopeRef{Type: critiqueapi.ScopeTypeAsset, ID: asset.ID},
			ObjectID: asset.ID, Version: "1", Kind: critiqueapi.SourceKindImage,
		},
		InputFingerprint: "sha256:context-fixture", RubricVersion: "critique-rubric/v1", Payload: payload,
	}); err != nil {
		t.Fatalf("append critique report: %v", err)
	}
	return asset.ID, reportID
}

func newContextPlatformAgentStore(t *testing.T, g *platformTestGraph) *store.S {
	t.Helper()
	st, err := store.New(store.Deps{
		DB: store.WrapSQL(g.db), Dialect: store.SQLite, Now: g.clock.Now, NewID: slice2ASeqIDs(),
		OwnerGate: agentLifecycleOwnerGate{}, RunOccupancy: agentLifecycleOccupancy{},
	})
	if err != nil {
		t.Fatalf("agent store: %v", err)
	}
	return st
}

func seedContextPlatformRun(t *testing.T, g *platformTestGraph, st *store.S, owner, runID, sessionID, scopeType, scopeID string, selections []map[string]string) {
	t.Helper()
	if err := st.CreateRun(g.ctx, store.Run{
		ID: runID, SessionID: sessionID, UserID: owner, ScopeType: scopeType, ScopeID: scopeID,
		DefinitionID: assembly.DefaultAgentDefinitionID, DefinitionVersion: assembly.DefaultAgentDefinitionVersion,
	}); err != nil {
		t.Fatalf("CreateRun %s: %v", runID, err)
	}
	input := map[string]any{"text": "review the selection"}
	if len(selections) > 0 {
		input["selections"] = selections
	}
	snapshot := map[string]any{
		"run_id": runID, "session_id": sessionID, "owner_user_id": owner,
		"scope": map[string]any{"type": scopeType, "id": scopeID},
		"input": input,
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveRunSnapshot(g.ctx, owner, runID, string(raw)); err != nil {
		t.Fatalf("SaveRunSnapshot %s: %v", runID, err)
	}
}

func invokeContextPlatformTool(t *testing.T, g *platformTestGraph, userID, name string, args any) (toolapi.Result, error) {
	t.Helper()
	spec, provider, err := g.graph.AgentToolCatalog().Resolve(toolapi.Name(name), 1)
	if err != nil {
		t.Fatalf("resolve %s v1: %v", name, err)
	}
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return provider.Invoke(g.ctx, toolapi.Call{
		Name:   spec.Name,
		Run:    toolapi.RunRef{RunID: "run_tool_ctx", LeaseID: "lease_tool_ctx", Surface: "agent", ScopeID: "scope_tool_ctx"},
		Caller: toolapi.PrincipalView{UserID: userID}, Args: raw, IdemKey: "op_tool_ctx",
	})
}

func contextPlatformToolError(t *testing.T, err error) *toolapi.Error {
	t.Helper()
	var toolErr *toolapi.Error
	if !errors.As(err, &toolErr) || toolErr == nil {
		t.Fatalf("error is not a classified toolapi.Error: %v", err)
	}
	return toolErr
}

func contextPlatformSystem(t *testing.T, requestJSON []byte) string {
	t.Helper()
	var request map[string]json.RawMessage
	if err := json.Unmarshal(requestJSON, &request); err != nil || request == nil {
		t.Fatalf("request is not a JSON object: %v (%s)", err, requestJSON)
	}
	raw, ok := request["system"]
	if !ok {
		return ""
	}
	var system string
	if err := json.Unmarshal(raw, &system); err != nil {
		t.Fatalf("system is not a string: %v", err)
	}
	return system
}

func contextPlatformResultText(t *testing.T, result toolapi.Result) string {
	t.Helper()
	if len(result.Content) == 0 {
		t.Fatal("tool result has no content")
	}
	var b strings.Builder
	for _, content := range result.Content {
		b.WriteString(content.Text)
	}
	return b.String()
}

// TestAgentToolProviderParityOfflineAndRuntime pins the single registration
// source: the offline export provider list and the live runtime catalog must
// resolve to the exact same tool specs (names, versions, schemas, approval,
// write flag, cost, surfaces and scopes), item by item.
func TestAgentToolProviderParityOfflineAndRuntime(t *testing.T) {
	g := newPlatformTestGraph(t)
	offline := assembly.AgentToolProviders()
	runtime := g.graph.AgentToolProviders()
	if len(offline) != 2 || len(runtime) != 2 {
		t.Fatalf("provider counts offline=%d runtime=%d, want 2 and 2", len(offline), len(runtime))
	}
	for i := range offline {
		if offline[i] == runtime[i] {
			t.Fatalf("provider %d is the same instance in offline export and runtime; offline stubs must not enter the runtime", i)
		}
	}
	offlineByName := map[toolapi.Name]toolapi.Spec{}
	for _, provider := range offline {
		for _, spec := range provider.Tools() {
			if _, dup := offlineByName[spec.Name]; dup {
				t.Fatalf("offline provider list duplicates %s", spec.Name)
			}
			offlineByName[spec.Name] = spec
		}
	}
	catalog := g.graph.AgentToolCatalog()
	if catalog == nil {
		t.Fatal("runtime agent tool catalog is nil")
	}
	runtimeSpecs := catalog.Catalog()
	if len(runtimeSpecs) != 12 || len(offlineByName) != 12 {
		t.Fatalf("catalog sizes runtime=%d offline=%d, want 12 (8 Critique + 4 Drama)", len(runtimeSpecs), len(offlineByName))
	}
	for _, live := range runtimeSpecs {
		exported, ok := offlineByName[live.Name]
		if !ok {
			t.Fatalf("offline export lacks runtime tool %s", live.Name)
		}
		if live.Version != exported.Version || live.Write != exported.Write || live.Approval != exported.Approval ||
			!reflect.DeepEqual(live.Surfaces, exported.Surfaces) || !reflect.DeepEqual(live.Scopes, exported.Scopes) ||
			!reflect.DeepEqual(live.Cost, exported.Cost) {
			t.Fatalf("tool %s metadata drift: runtime=%+v offline=%+v", live.Name, live, exported)
		}
		if string(live.InputSchema) != string(exported.InputSchema) {
			t.Fatalf("tool %s input_schema drift:\nruntime=%s\noffline=%s", live.Name, live.InputSchema, exported.InputSchema)
		}
		if string(live.OutputSchema) != string(exported.OutputSchema) {
			t.Fatalf("tool %s output_schema drift:\nruntime=%s\noffline=%s", live.Name, live.OutputSchema, exported.OutputSchema)
		}
	}
	if len(offlineByName) != len(runtimeSpecs) {
		t.Fatalf("offline catalog has tools absent from the runtime: offline=%d runtime=%d", len(offlineByName), len(runtimeSpecs))
	}
}

// TestPlatformAgentToolsRealProvidersIsolation covers the real assembled
// Critique and Drama providers through the live catalog: one read tool of each
// domain returns live stored data to the owner, while cross-account calls,
// cross-work locators and disabled-feature calls disclose nothing.
func TestPlatformAgentToolsRealProvidersIsolation(t *testing.T) {
	g := newPlatformTestGraph(t)
	setContextPlatformDrama(t, g, true)
	work, episode := seedContextPlatformDramaWork(t, g, "Agent Context Drama Work", "第一集 初遇", "第一章的正文内容足够用于分集测试。")
	assetID, reportID := seedContextPlatformCritiqueReport(t, g, "Agent Context Critique Image", "overall-ctx-fixture-marker")

	// Owner reads one Critique tool and one Drama tool through the real catalog.
	reportResult, err := invokeContextPlatformTool(t, g, g.user.UserID, string(critiqueagent.ToolReportRead), map[string]any{"report_id": reportID})
	if err != nil {
		t.Fatalf("owner critique.report.read: %v", err)
	}
	reportText := contextPlatformResultText(t, reportResult)
	if !strings.Contains(reportText, reportID) || !strings.Contains(reportText, "overall-ctx-fixture-marker") {
		t.Fatalf("critique.report.read did not return the stored report: %s", reportText)
	}
	episodeResult, err := invokeContextPlatformTool(t, g, g.user.UserID, string(dramaagent.ToolEpisodeRead), map[string]any{
		"work_id": work.ID, "episode_id": episode.ID,
	})
	if err != nil {
		t.Fatalf("owner drama.episode.read: %v", err)
	}
	episodeText := contextPlatformResultText(t, episodeResult)
	if !strings.Contains(episodeText, episode.ID) || !strings.Contains(episodeText, work.ID) {
		t.Fatalf("drama.episode.read did not return the stored episode: %s", episodeText)
	}

	// Cross-account: the other user cannot read either owner record and gets no
	// record content back.
	if res, err := invokeContextPlatformTool(t, g, g.other.UserID, string(critiqueagent.ToolReportRead), map[string]any{"report_id": reportID}); err == nil {
		t.Fatalf("cross-account critique.report.read succeeded: %s", contextPlatformResultText(t, res))
	} else {
		_ = contextPlatformToolError(t, err)
		if len(res.Content) != 0 || strings.Contains(err.Error(), "overall-ctx-fixture-marker") {
			t.Fatalf("cross-account critique read disclosed data: res=%+v err=%v", res, err)
		}
	}
	if res, err := invokeContextPlatformTool(t, g, g.other.UserID, string(dramaagent.ToolEpisodeRead), map[string]any{
		"work_id": work.ID, "episode_id": episode.ID,
	}); err == nil {
		t.Fatalf("cross-account drama.episode.read succeeded: %s", contextPlatformResultText(t, res))
	} else {
		if class := contextPlatformToolError(t, err).Class; class != toolapi.ErrDenied {
			t.Fatalf("cross-account drama read class = %v, want denied (%v)", class, err)
		}
		if len(res.Content) != 0 || strings.Contains(err.Error(), work.ID) || strings.Contains(err.Error(), episode.ID) {
			t.Fatalf("cross-account drama read disclosed the work: res=%+v err=%v", res, err)
		}
	}
	if res, err := invokeContextPlatformTool(t, g, g.other.UserID, string(dramaagent.ToolWorkList), map[string]any{}); err != nil {
		t.Fatalf("other drama.work.list: %v", err)
	} else if text := contextPlatformResultText(t, res); strings.Contains(text, "Agent Context Drama Work") || strings.Contains(text, work.ID) {
		t.Fatalf("drama.work.list leaked another account's work: %s", text)
	}

	// Scope isolation: an episode locator from a second work cannot be read
	// under the first work's scope, and a second work's episode is not disclosed.
	_, otherEpisode := seedContextPlatformDramaWork(t, g, "Agent Context Drama Work Two", "第二集 重逢", "第二章的正文内容足够用于分集测试。")
	if otherEpisode.ID == episode.ID {
		t.Fatal("drama fixture produced identical episode ids")
	}
	if res, err := invokeContextPlatformTool(t, g, g.user.UserID, string(dramaagent.ToolEpisodeRead), map[string]any{
		"work_id": work.ID, "episode_id": otherEpisode.ID,
	}); err == nil {
		t.Fatalf("cross-work drama.episode.read succeeded: %s", contextPlatformResultText(t, res))
	} else {
		// Both works belong to the caller, so the cross-work rejection names the
		// locator it was given; what must never come back is the other episode's body.
		if class := contextPlatformToolError(t, err).Class; class == toolapi.ErrUnavailable || class == toolapi.ErrInternal {
			t.Fatalf("cross-work read class = %v, want a classified rejection (%v)", class, err)
		}
		if len(res.Content) != 0 || strings.Contains(err.Error(), "第二集 重逢") {
			t.Fatalf("cross-work read disclosed the other episode body: res=%+v err=%v", res, err)
		}
	}

	// Disabled feature: the Drama tools stay registered but disclose no work,
	// title or id while the feature switch is off.
	setContextPlatformDrama(t, g, false)
	if res, err := invokeContextPlatformTool(t, g, g.user.UserID, string(dramaagent.ToolWorkList), map[string]any{}); err == nil {
		t.Fatalf("drama.work.list while disabled succeeded: %s", contextPlatformResultText(t, res))
	} else {
		if class := contextPlatformToolError(t, err).Class; class != toolapi.ErrDenied {
			t.Fatalf("disabled drama list class = %v, want denied (%v)", class, err)
		}
		if len(res.Content) != 0 || strings.Contains(err.Error(), "Agent Context Drama Work") || strings.Contains(err.Error(), work.ID) {
			t.Fatalf("disabled drama list disclosed work data: res=%+v err=%v", res, err)
		}
	}
	// Domains without a registered provider (shortplay, canvas) are not
	// advertised as tools at all.
	for _, spec := range g.graph.AgentToolCatalog().Catalog() {
		name := string(spec.Name)
		if strings.HasPrefix(name, "shortplay.") || strings.HasPrefix(name, "canvas.") {
			t.Fatalf("unregistered domain tool %q is visible in the catalog", name)
		}
	}
	if assetID == "" {
		t.Fatal("critique fixture asset id missing")
	}
}

// TestPlatformAgentContextReachesModelStepWithRealProviders wires the real
// platform Critique/Drama context providers into the model-step decorator and
// proves both fragments reach the canonical model request without touching the
// other request fields. Cross-account, cross-work and disabled-feature runs
// prove selections never grant access, optional errors are tolerated and
// omitted, and disabled items are not disclosed.
func TestPlatformAgentContextReachesModelStepWithRealProviders(t *testing.T) {
	g := newPlatformTestGraph(t)
	setContextPlatformDrama(t, g, true)
	work, episode := seedContextPlatformDramaWork(t, g, "Agent Context Drama Work", "第一集 初遇", "第一章的正文内容足够用于分集测试。")
	assetID, reportID := seedContextPlatformCritiqueReport(t, g, "Agent Context Critique Image", "overall-ctx-fixture-marker")
	_, otherEpisode := seedContextPlatformDramaWork(t, g, "Agent Context Drama Work Two", "第二集 重逢", "第二章的正文内容足够用于分集测试。")

	st := newContextPlatformAgentStore(t, g)
	providers := g.graph.AgentContextProviders()
	if len(providers) != 2 {
		t.Fatalf("platform context providers = %d, want 2", len(providers))
	}
	selections := []map[string]string{
		{"id": episode.ID, "kind": "drama_episode", "ref": episode.ID},
		{"id": assetID, "kind": "asset_image", "ref": assetID},
	}
	seedContextPlatformRun(t, g, st, g.user.UserID, "run_ctx_real", "sess_ctx_real", "drama", work.ID, selections)
	base := []byte(`{"messages":[{"role":"user","content":"review the selected episode"}],"system":"base-system-prompt","tools":["critique.report.read","drama.episode.read"],"resolved_tools":[{"name":"critique.report.read","version":1,"input_schema":{"type":"object"}}],"max_output_tokens":128}`)

	newRunner := func(inner workerhttp.ModelStepRunner, list []agentcontextapi.Provider) workerhttp.ModelStepRunner {
		t.Helper()
		runner, err := assembly.NewAgentContextModelStepRunner(inner, st, list, g.clock.Now)
		if err != nil {
			t.Fatalf("NewAgentContextModelStepRunner: %v", err)
		}
		return runner
	}

	// Owner: both real domain providers contribute their current context.
	inner := &contextPlatformInner{}
	runner := newRunner(inner, providers)
	if _, err := runner.ModelStep(g.ctx, workerhttp.ModelStepInput{
		WorkerID: "worker-1", OwnerUserID: g.user.UserID, RunID: "run_ctx_real", StepID: "ms_real", StepIndex: 0,
		ModelID: "text-agent", MaxOutputTokens: 128, RequestJSON: base,
	}); err != nil {
		t.Fatalf("owner context ModelStep: %v", err)
	}
	calls, inputs := inner.snapshot()
	if calls != 1 || len(inputs) != 1 {
		t.Fatalf("inner calls = %d, want 1", calls)
	}
	system := contextPlatformSystem(t, inputs[0].RequestJSON)
	if !strings.HasPrefix(system, "base-system-prompt\n\n[bashart-step-context]") {
		t.Fatalf("base system prompt was not preserved before the context block: %q", system)
	}
	// Real Critique report and real Drama episode context both reached the model.
	for _, want := range []string{reportID, "overall-ctx-fixture-marker", "Critique 批改报告", episode.ID, work.ID, "短剧分集（只读）"} {
		if !strings.Contains(system, want) {
			t.Fatalf("model system context lacks %q: %q", want, system)
		}
	}
	if strings.Index(system, "Critique 批改报告") > strings.Index(system, "短剧分集（只读）") {
		t.Fatalf("provider context order is not Critique then Drama: %q", system)
	}
	var baseObj, decoratedObj map[string]json.RawMessage
	if err := json.Unmarshal(base, &baseObj); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(inputs[0].RequestJSON, &decoratedObj); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"messages", "tools", "resolved_tools", "max_output_tokens"} {
		if string(decoratedObj[field]) != string(baseObj[field]) {
			t.Fatalf("field %s changed by context injection: %s -> %s", field, baseObj[field], decoratedObj[field])
		}
	}

	// Cross-account: the frozen snapshot owner is the other user while the
	// selections still point at the first user's episode and asset. Selections
	// are locators only: Drama denies and is omitted, Critique finds nothing,
	// and the model receives the unchanged request.
	seedContextPlatformRun(t, g, st, g.other.UserID, "run_ctx_other", "sess_ctx_other", "drama", work.ID, selections)
	otherInner := &contextPlatformInner{}
	otherRunner := newRunner(otherInner, providers)
	if _, err := otherRunner.ModelStep(g.ctx, workerhttp.ModelStepInput{
		WorkerID: "worker-1", OwnerUserID: g.other.UserID, RunID: "run_ctx_other", StepID: "ms_other", StepIndex: 0,
		ModelID: "text-agent", MaxOutputTokens: 128, RequestJSON: base,
	}); err != nil {
		t.Fatalf("cross-account context ModelStep: %v", err)
	}
	otherCalls, otherInputs := otherInner.snapshot()
	if otherCalls != 1 {
		t.Fatalf("cross-account inner calls = %d, want 1", otherCalls)
	}
	if string(otherInputs[0].RequestJSON) != string(base) {
		t.Fatalf("cross-account run injected forbidden context: %s", otherInputs[0].RequestJSON)
	}
	otherSystem := contextPlatformSystem(t, otherInputs[0].RequestJSON)
	for _, forbidden := range []string{reportID, "overall-ctx-fixture-marker", episode.ID, work.ID, "短剧分集（只读）"} {
		if strings.Contains(otherSystem, forbidden) {
			t.Fatalf("cross-account context disclosed %q: %q", forbidden, otherSystem)
		}
	}

	// Scope isolation: same owner, but the selection names an episode that
	// belongs to a different work than the frozen scope. Drama fails closed and
	// the other episode is not disclosed; Critique has no asset selection here.
	seedContextPlatformRun(t, g, st, g.user.UserID, "run_ctx_crosswork", "sess_ctx_crosswork", "drama", work.ID,
		[]map[string]string{{"id": otherEpisode.ID, "kind": "drama_episode", "ref": otherEpisode.ID}})
	crossInner := &contextPlatformInner{}
	crossRunner := newRunner(crossInner, providers)
	if _, err := crossRunner.ModelStep(g.ctx, workerhttp.ModelStepInput{
		WorkerID: "worker-1", OwnerUserID: g.user.UserID, RunID: "run_ctx_crosswork", StepID: "ms_crosswork", StepIndex: 0,
		ModelID: "text-agent", MaxOutputTokens: 128, RequestJSON: base,
	}); err != nil {
		t.Fatalf("cross-work context ModelStep: %v", err)
	}
	crossCalls, crossInputs := crossInner.snapshot()
	if crossCalls != 1 {
		t.Fatalf("cross-work inner calls = %d, want 1", crossCalls)
	}
	if string(crossInputs[0].RequestJSON) != string(base) {
		t.Fatalf("cross-work run injected context from the wrong episode: %s", crossInputs[0].RequestJSON)
	}
	if system := contextPlatformSystem(t, crossInputs[0].RequestJSON); strings.Contains(system, otherEpisode.ID) {
		t.Fatalf("cross-work context disclosed the other episode: %q", system)
	}

	// Optional error tolerated + disabled item not disclosed: with the Drama
	// feature off, Drama's provider fails closed and is recorded as an optional
	// omission; Critique still contributes its report and the step proceeds.
	setContextPlatformDrama(t, g, false)
	seedContextPlatformRun(t, g, st, g.user.UserID, "run_ctx_disabled", "sess_ctx_disabled", "drama", work.ID, selections)
	disabledInner := &contextPlatformInner{}
	disabledRunner := newRunner(disabledInner, providers)
	if _, err := disabledRunner.ModelStep(g.ctx, workerhttp.ModelStepInput{
		WorkerID: "worker-1", OwnerUserID: g.user.UserID, RunID: "run_ctx_disabled", StepID: "ms_disabled", StepIndex: 0,
		ModelID: "text-agent", MaxOutputTokens: 128, RequestJSON: base,
	}); err != nil {
		t.Fatalf("optional context failure must not fail the step: %v", err)
	}
	disabledCalls, disabledInputs := disabledInner.snapshot()
	if disabledCalls != 1 {
		t.Fatalf("disabled-feature inner calls = %d, want 1", disabledCalls)
	}
	disabledSystem := contextPlatformSystem(t, disabledInputs[0].RequestJSON)
	if !strings.Contains(disabledSystem, "overall-ctx-fixture-marker") || !strings.Contains(disabledSystem, reportID) {
		t.Fatalf("Critique context should still reach the step while Drama is disabled: %q", disabledSystem)
	}
	if strings.Contains(disabledSystem, episode.ID) || strings.Contains(disabledSystem, work.ID) || strings.Contains(disabledSystem, "短剧分集（只读）") {
		t.Fatalf("disabled Drama context disclosed episode data: %q", disabledSystem)
	}
}

// TestPlatformAgentContextRequiredFailureStopsBeforeModel appends required
// context providers to the real Critique/Drama provider list: a required
// fragment that is missing or over the step budget stops the step before the
// inner model-step runner (and therefore before any upstream/provider call).
func TestPlatformAgentContextRequiredFailureStopsBeforeModel(t *testing.T) {
	g := newPlatformTestGraph(t)
	setContextPlatformDrama(t, g, true)
	work, episode := seedContextPlatformDramaWork(t, g, "Agent Context Drama Work", "第一集 初遇", "第一章的正文内容足够用于分集测试。")
	assetID, _ := seedContextPlatformCritiqueReport(t, g, "Agent Context Critique Image", "overall-ctx-fixture-marker")
	st := newContextPlatformAgentStore(t, g)
	selections := []map[string]string{
		{"id": episode.ID, "kind": "drama_episode", "ref": episode.ID},
		{"id": assetID, "kind": "asset_image", "ref": assetID},
	}
	seedContextPlatformRun(t, g, st, g.user.UserID, "run_ctx_required", "sess_ctx_required", "drama", work.ID, selections)
	base := []byte(`{"messages":[{"role":"user","content":"hi"}],"max_output_tokens":64}`)

	cases := []struct {
		name     string
		required *contextPlatformRequiredProvider
		wantCode string
	}{
		{"required_missing", &contextPlatformRequiredProvider{name: "required.context"}, "unavailable"},
		{"required_over_budget", &contextPlatformRequiredProvider{name: "required.context", fragments: []agentcontextapi.Fragment{
			{ID: "big", Key: "big", Text: "too-big-body", Tokens: 9000},
		}}, "invalid_value"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inner := &contextPlatformInner{}
			providers := append(append([]agentcontextapi.Provider(nil), g.graph.AgentContextProviders()...), tc.required)
			runner, err := assembly.NewAgentContextModelStepRunner(inner, st, providers, g.clock.Now)
			if err != nil {
				t.Fatalf("NewAgentContextModelStepRunner: %v", err)
			}
			_, err = runner.ModelStep(g.ctx, workerhttp.ModelStepInput{
				WorkerID: "worker-1", OwnerUserID: g.user.UserID, RunID: "run_ctx_required", StepID: "ms_" + tc.name, StepIndex: 0,
				ModelID: "text-agent", MaxOutputTokens: 64, RequestJSON: base,
			})
			var frame *workerhttp.FrameError
			if !errors.As(err, &frame) || frame.Code != tc.wantCode {
				t.Fatalf("required context error = %v, want frame code %q", err, tc.wantCode)
			}
			if calls, _ := inner.snapshot(); calls != 0 {
				t.Fatalf("inner model runner called %d times after required context failure", calls)
			}
		})
	}
}
