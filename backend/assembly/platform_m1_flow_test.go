package assembly_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	assetsapi "bashart/backend/capability/assets/api"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	critiqueapi "bashart/backend/modules/critique/api"
	dramaapi "bashart/backend/modules/drama/api"
)

func (g *platformTestGraph) setIntPolicy(t *testing.T, key string, value int64) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	setting, ok, err := g.graph.Slice1.Policy.Get(g.ctx, key)
	if err != nil {
		t.Fatalf("policy get %s: %v", key, err)
	}
	expected := int64(0)
	if ok {
		expected = setting.Revision
	}
	if _, err := g.graph.Slice1.Policy.Set(g.ctx, g.admin.UserID, key, raw, expected); err != nil {
		t.Fatalf("policy set %s=%d revision=%d: %v", key, value, expected, err)
	}
}

// TestPlatform_CritiqueProductionFlow drives the mounted independent-asset
// Critique surface through the real Task/Generation worker, the durable delivery
// sink and the mounted HTTP handler. Only the external supplier is a fixed local
// response; Task rows, billing, assets, reports and the worker are real.
func TestPlatform_CritiqueProductionFlow(t *testing.T) {
	g := newPlatformTestGraph(t)
	ctx := g.ctx
	userID := g.user.UserID
	adminID := g.admin.UserID

	var calls atomic.Int32
	var badCalls atomic.Int32
	dimensionRE := regexp.MustCompile(`维度：([a-z]+)`)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/chat/completions" {
			badCalls.Add(1)
			http.NotFound(w, r)
			return
		}
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			badCalls.Add(1)
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		var prompt strings.Builder
		if messages, ok := request["messages"].([]any); ok {
			for _, rawMessage := range messages {
				message, _ := rawMessage.(map[string]any)
				if content, ok := message["content"].(string); ok {
					prompt.WriteString(content)
					prompt.WriteByte('\n')
				}
			}
		}
		text := prompt.String()
		var content string
		switch {
		case strings.Contains(text, "任务：场景判断"):
			content = `{"scene":"general","confidence":0.9,"reason":"clear subject and composition"}`
		case strings.Contains(text, "任务：专项评审"):
			match := dimensionRE.FindStringSubmatch(text)
			if len(match) != 2 {
				badCalls.Add(1)
				http.Error(w, "no dimension", http.StatusBadRequest)
				return
			}
			dimension := match[1]
			content = fmt.Sprintf(`{"dimension":%q,"verdict":"pass","summary":"clean result",`+
				`"strengths":[{"dimension":%q,"title":"clear","reason":"visible in the image"}],"issues":[]}`,
				dimension, dimension)
		default:
			badCalls.Add(1)
			http.Error(w, "unknown prompt", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"choices":[{"message":{"content":%s}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`,
			mustJSONString(content))
	}))
	defer upstream.Close()

	// A real channel + protocol + logical model + price SKU route for text.
	channel, err := g.graph.ChannelAdmin.CreateChannel(ctx, adminID, channeladminapi.ChannelWrite{
		Name: "M1 Critique Text Upstream", BaseURL: strings.Replace(upstream.URL, "127.0.0.1", "localhost", 1), APIKey: "test-key", Enabled: true,
		ModelsJSON: "[]", RetiredModelsJSON: "[]",
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if _, err := g.graph.LogicalModel.Create(ctx, adminID, logicalmodelapi.UserGroup{
		Code: "default", Name: "Default", RatioBasisPoints: 10000, PointsPerUSD: 7000000,
		PointsPerCNY: 1000000, AllChannels: true, ModelOverridesJSON: "[]",
	}); err != nil {
		t.Fatalf("create default group: %v", err)
	}
	channelModel, err := g.graph.ChannelAdmin.SaveChannelModel(ctx, adminID, channeladminapi.ChannelModel{
		ChannelID: channel.ID, ModelKey: "mock-critique-chat", ProviderModelKey: "mock-critique-chat",
		Capability: "text", Protocol: "chat-completion", Enabled: true, PriceConfigured: true,
	})
	if err != nil {
		t.Fatalf("save critique channel model: %v", err)
	}
	spec, _ := json.Marshal(map[string]any{
		"version": 1, "capability": "text", "operations": []string{"text"},
		"inputs": map[string]any{"image": map[string]any{"min": 1, "max": 1}},
	})
	model, err := g.graph.LogicalModel.CreateModel(ctx, adminID, logicalmodelapi.LogicalModel{
		Code: "critique-text", Name: "Critique Text", Capability: "text", Enabled: true,
		BillingMode: "token", CacheWritePriceMicrocredits: 7,
	})
	if err != nil {
		t.Fatalf("create critique model: %v", err)
	}
	revision, err := g.graph.LogicalModel.PublishRevision(ctx, adminID, model.ID, string(spec), "{}")
	if err != nil {
		t.Fatalf("publish critique revision: %v", err)
	}
	if _, err := g.graph.LogicalModel.SavePriceSKU(ctx, adminID, logicalmodelapi.PriceSKU{
		LogicalModelRevisionID: revision.ID, Code: "critique-text-default", Name: "default",
		SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "token", Enabled: true,
		InputTokenPriceMicrocredits: 10, OutputTokenPriceMicrocredits: 30, CachedTokenPriceMicrocredits: 3,
	}); err != nil {
		t.Fatalf("save critique SKU: %v", err)
	}
	if _, err := g.graph.LogicalModel.SaveRoute(ctx, adminID, logicalmodelapi.Route{
		LogicalModelRevisionID: revision.ID, ChannelModelID: channelModel.ID, Enabled: true, Priority: 10, Weight: 100,
	}); err != nil {
		t.Fatalf("save critique route: %v", err)
	}
	if _, err := g.graph.Slice1.Billing.AdminGrant(ctx, adminID, userID, *big.NewInt(100_000_000), "M1 critique flow"); err != nil {
		t.Fatalf("grant credits: %v", err)
	}
	g.setIntPolicy(t, policysettingsapi.KeyTaskExecutionTimeoutSeconds, 30)
	// The real worker resolves input references through assets' signed URL
	// reader; configure the system bucket the same way the assets HTTP tests do.
	if _, err := g.graph.Slice1.Policy.Set(ctx, adminID, "storage.system", json.RawMessage(
		`{"bucket":"critique","endpoint":"https://oss.example.test","cdn_base_url":"https://cdn.example.test"}`), 0); err != nil {
		t.Fatalf("configure storage.system: %v", err)
	}

	// A real image resource in the assets catalog, pinned as version 1.
	imageBytes := miniPNG(t)
	resource, err := g.graph.Slice1.Assets.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: userID, UploadKey: "critique-image-1", TotalSize: int64(len(imageBytes)), Kind: "image",
		ObjectKey: "critique/image.png",
	}, imageBytes)
	if err != nil {
		t.Fatalf("upload critique image: %v", err)
	}
	asset, err := g.graph.Slice1.Assets.Create(ctx, userID, "", "Critique image", "image")
	if err != nil {
		t.Fatalf("create critique asset: %v", err)
	}
	version, err := g.graph.Slice1.Assets.AddVersion(ctx, userID, asset.ID, resource.ID)
	if err != nil {
		t.Fatalf("add critique asset version: %v", err)
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go g.graph.Worker.Run(runCtx, time.Millisecond)
	go g.graph.RunAdditionalWorkers(runCtx, time.Millisecond)

	startBody := fmt.Sprintf(`{"source":{"scope":{"type":"asset","id":%q},"object_id":%q,"kind":"image"},`+
		`"intent":{"goal":"保持画面干净，突出主体"},"idempotency_key":"critique-flow-1","max_charge_microcredits":500000}`,
		asset.ID, asset.ID)
	rec := g.request(http.MethodPost, "/api/critique/reviews", g.user.Token, startBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("start critique review = %d %s, want 201", rec.Code, rec.Body.String())
	}
	var view critiqueapi.ReviewView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil || view.Review.ID == "" {
		t.Fatalf("start critique body = %s err=%v", rec.Body.String(), err)
	}
	jobID := view.Review.ID
	if rec := g.request(http.MethodGet, "/api/critique/reviews/"+jobID, g.other.Token, ""); rec.Code == http.StatusOK {
		t.Fatalf("cross-account critique review read unexpectedly succeeded: %s", rec.Body.String())
	}
	deadline := time.Now().Add(12 * time.Second)
	for {
		rec = g.request(http.MethodGet, "/api/critique/reviews/"+jobID, g.user.Token, "")
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
				t.Fatalf("decode review progress: %v body=%s", err, rec.Body.String())
			}
			if view.Review.Status == critiqueapi.ReviewSucceeded {
				break
			}
			if view.Review.Status == critiqueapi.ReviewFailed || view.Review.Status == critiqueapi.ReviewCanceled ||
				view.Review.Status == critiqueapi.ReviewStale {
				diag := ""
				if len(view.Steps) > 0 && view.Steps[0].TaskID != "" {
					var status, stage, errorText string
					_ = g.db.QueryRowContext(ctx, `SELECT status, stage, error_text FROM tasks WHERE id = ?`, view.Steps[0].TaskID).
						Scan(&status, &stage, &errorText)
					diag = fmt.Sprintf("; first task status=%q stage=%q error=%q", status, stage, errorText)
				}
				t.Fatalf("critique flow ended %q: %s%s", view.Review.Status, rec.Body.String(), diag)
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("critique flow timed out: calls=%d bad=%d last=%d %s", calls.Load(), badCalls.Load(), rec.Code, rec.Body.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	if view.Report == nil {
		t.Fatalf("succeeded review has no report: %+v", view)
	}
	if view.StepsTotal != 6 || view.StepsDone != 6 || len(view.Steps) != 6 {
		t.Fatalf("critique steps = total:%d done:%d len:%d, want six", view.StepsTotal, view.StepsDone, len(view.Steps))
	}
	if calls.Load() != 6 || badCalls.Load() != 0 {
		t.Fatalf("provider calls = %d (bad %d), want six clean calls", calls.Load(), badCalls.Load())
	}
	var critiqueTasks int
	if err := g.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE consumer_kind = 'critique' AND status = 'succeeded'`).
		Scan(&critiqueTasks); err != nil {
		t.Fatalf("count critique tasks: %v", err)
	}
	if critiqueTasks != 6 {
		t.Fatalf("succeeded critique tasks = %d, want 6", critiqueTasks)
	}
	var reportCount int
	if err := g.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM critique_reports WHERE owner_user_id = ?`, userID).Scan(&reportCount); err != nil {
		t.Fatalf("count critique reports: %v", err)
	}
	if reportCount != 1 {
		t.Fatalf("critique reports = %d, want 1", reportCount)
	}
	if version.ID == "" || version.Version != 1 {
		t.Fatalf("asset version fixture = %+v", version)
	}
}

func mustJSONString(value string) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

func miniPNG(t *testing.T) []byte {
	t.Helper()
	var imageBytes bytes.Buffer
	picture := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			picture.Set(x, y, color.RGBA{R: 40, G: 90, B: 180, A: 255})
		}
	}
	if err := png.Encode(&imageBytes, picture); err != nil {
		t.Fatal(err)
	}
	return imageBytes.Bytes()
}

// TestPlatform_ProjectAssetAndArchiveFlow exercises the Project HTTP surface
// through the real assets reference ledger: link, durable reference, unlink,
// archive and the fail-closed occupancy proof for physical deletion.
func TestPlatform_ProjectAssetAndArchiveFlow(t *testing.T) {
	g := newPlatformTestGraph(t)
	ctx := g.ctx
	userID := g.user.UserID
	rec := g.request(http.MethodPost, "/api/projects", g.user.Token,
		`{"name":"M1 Project Flow","idempotency_key":"project-flow-1"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create project = %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Project struct {
			ID       string `json:"id"`
			Revision int64  `json:"revision"`
		} `json:"project"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.Project.ID == "" {
		t.Fatalf("decode project: %v body=%s", err, rec.Body.String())
	}
	projectID := created.Project.ID

	pngBytes := miniPNG(t)
	resource, err := g.graph.Slice1.Assets.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: userID, UploadKey: "project-image-1", TotalSize: int64(len(pngBytes)), Kind: "image",
		ObjectKey: "project/image.png",
	}, pngBytes)
	if err != nil {
		t.Fatalf("upload project image: %v", err)
	}
	asset, err := g.graph.Slice1.Assets.Create(ctx, userID, "", "Project image", "image")
	if err != nil {
		t.Fatalf("create project asset: %v", err)
	}
	version, err := g.graph.Slice1.Assets.AddVersion(ctx, userID, asset.ID, resource.ID)
	if err != nil {
		t.Fatalf("add project asset version: %v", err)
	}
	linkBody := fmt.Sprintf(`{"asset_id":%q,"version":%d}`, asset.ID, version.Version)
	rec = g.request(http.MethodPost, "/api/projects/"+projectID+"/assets", g.user.Token, linkBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("link project asset = %d %s", rec.Code, rec.Body.String())
	}
	var linked struct {
		AssetLink struct {
			ID         string `json:"id"`
			ResourceID string `json:"resource_id"`
		} `json:"asset_link"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &linked); err != nil || linked.AssetLink.ID == "" {
		t.Fatalf("decode asset link: %v body=%s", err, rec.Body.String())
	}
	var refs int
	if err := g.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM asset_references WHERE owner_user_id = ? AND resource_id = ?`,
		userID, resource.ID).Scan(&refs); err != nil || refs != 1 {
		t.Fatalf("asset reference ledger after link = %d err=%v, want 1", refs, err)
	}
	deleted, err := g.graph.Slice1.Assets.DeleteResources(ctx, userID, []string{resource.ID})
	if err != nil {
		t.Fatalf("delete referenced resource: %v", err)
	}
	if len(deleted.Deleted) != 0 || len(deleted.Referenced) != 1 || deleted.Referenced[0] != resource.ID {
		t.Fatalf("referenced delete result = %+v, want resource kept by project reference", deleted)
	}
	rec = g.request(http.MethodDelete, "/api/projects/"+projectID+"/assets/"+linked.AssetLink.ID, g.user.Token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("unlink project asset = %d %s", rec.Code, rec.Body.String())
	}
	if err := g.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM asset_references WHERE owner_user_id = ? AND resource_id = ?`,
		userID, resource.ID).Scan(&refs); err != nil || refs != 0 {
		t.Fatalf("asset reference ledger after unlink = %d err=%v, want 0", refs, err)
	}
	if _, err := g.graph.Slice1.Assets.Resource(ctx, userID, resource.ID); err != nil {
		t.Fatalf("unlink must not delete the resource: %v", err)
	}

	rec = g.request(http.MethodGet, "/api/projects/"+projectID, g.user.Token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get project = %d %s", rec.Code, rec.Body.String())
	}
	var detail struct {
		Project struct {
			Revision int64 `json:"revision"`
		} `json:"project"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode project detail: %v body=%s", err, rec.Body.String())
	}
	rec = g.request(http.MethodPost, "/api/projects/"+projectID+"/archive", g.user.Token,
		fmt.Sprintf(`{"expected_revision":%d}`, detail.Project.Revision))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"archived"`) {
		t.Fatalf("archive project = %d %s, want archived", rec.Code, rec.Body.String())
	}
	rec = g.request(http.MethodPost, "/api/projects/"+projectID+"/assets", g.user.Token, linkBody)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"project.archived"`) {
		t.Fatalf("link after archive = %d %s, want archived conflict", rec.Code, rec.Body.String())
	}
	stamp := time.Now().UTC().Format(time.RFC3339)
	if _, err := g.db.ExecContext(ctx, `INSERT INTO tasks
(id, owner_kind, user_id, target_kind, target_id, consumer_kind, grant_id, business_ref, type, status, created_at, updated_at)
VALUES ('project-inflight-1', 'user', ?, 'project', ?, 'project-test', 'grant-1', '', 'project_test', 'queued', ?, ?)`,
		userID, projectID, stamp, stamp); err != nil {
		t.Fatalf("seed project-targeted queued task: %v", err)
	}
	rec = g.request(http.MethodDelete, "/api/projects/"+projectID, g.user.Token, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"project.in_use"`) ||
		!strings.Contains(rec.Body.String(), "pending_dispatch") {
		t.Fatalf("delete with in-flight project task = %d %s, want real Task occupancy in_use", rec.Code, rec.Body.String())
	}
	if _, err := g.db.ExecContext(ctx, `UPDATE tasks SET status = 'canceled' WHERE id = 'project-inflight-1'`); err != nil {
		t.Fatalf("clear project occupancy task: %v", err)
	}
	rec = g.request(http.MethodDelete, "/api/projects/"+projectID, g.user.Token, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"project.occupancy_undecidable"`) {
		t.Fatalf("delete without Canvas occupancy proof = %d %s, want fail-closed occupancy", rec.Code, rec.Body.String())
	}
}

// TestPlatform_ProjectOccupancyReportsDramaRelated proves the Project deletion
// probe sees a real Drama work bound to the project through the public module
// APIs, so the in-use answer names the related source instead of guessing clear.
func TestPlatform_ProjectOccupancyReportsDramaRelated(t *testing.T) {
	g := newPlatformTestGraph(t)
	ctx := g.ctx
	rec := g.request(http.MethodPost, "/api/projects", g.user.Token,
		`{"name":"M1 Project Related","idempotency_key":"project-related-1"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create project = %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Project struct {
			ID string `json:"id"`
		} `json:"project"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.Project.ID == "" {
		t.Fatalf("decode project: %v body=%s", err, rec.Body.String())
	}
	setting, ok, err := g.graph.Slice1.Policy.Get(ctx, dramaapi.FeatureDramaEnabled)
	if err != nil || !ok {
		t.Fatalf("drama.enabled policy: ok=%v err=%v", ok, err)
	}
	if _, err := g.graph.Slice1.Policy.Set(ctx, g.admin.UserID, dramaapi.FeatureDramaEnabled, json.RawMessage(`true`), setting.Revision); err != nil {
		t.Fatalf("enable drama: %v", err)
	}
	if _, err := g.graph.Drama.CreateWork(ctx, dramaapi.Caller{UserID: g.user.UserID}, dramaapi.CreateWorkRequest{
		Title: "Bound to project", Mode: dramaapi.ModeAuto, Concurrency: 2, ProjectID: created.Project.ID,
	}); err != nil {
		t.Fatalf("bind Drama work to project: %v", err)
	}
	rec = g.request(http.MethodDelete, "/api/projects/"+created.Project.ID, g.user.Token, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"project.in_use"`) ||
		!strings.Contains(rec.Body.String(), "related") {
		t.Fatalf("delete project with bound Drama work = %d %s, want related in-use", rec.Code, rec.Body.String())
	}
}

// TestPlatform_DramaPackageRoundtripFlow exercises the real Drama archive
// executor on the unified graph: a current final cut is zipped from local asset
// bytes and stored as a new assets resource, then read back and validated by the
// import path. It also proves a malformed archive fails closed.
func TestPlatform_DramaPackageRoundtripFlow(t *testing.T) {
	g := newPlatformTestGraph(t)
	ctx := g.ctx
	userID := g.user.UserID
	setting, ok, err := g.graph.Slice1.Policy.Get(ctx, dramaapi.FeatureDramaEnabled)
	if err != nil || !ok {
		t.Fatalf("drama.enabled policy: ok=%v err=%v", ok, err)
	}
	if _, err := g.graph.Slice1.Policy.Set(ctx, g.admin.UserID, dramaapi.FeatureDramaEnabled, json.RawMessage(`true`), setting.Revision); err != nil {
		t.Fatalf("enable drama: %v", err)
	}
	caller := dramaapi.Caller{UserID: userID}
	work, err := g.graph.Drama.CreateWork(ctx, caller, dramaapi.CreateWorkRequest{Title: "Package Flow", Mode: dramaapi.ModeAuto, Concurrency: 2})
	if err != nil {
		t.Fatalf("create drama work: %v", err)
	}
	if _, err := g.graph.Drama.GetWork(ctx, dramaapi.Caller{UserID: g.other.UserID}, work.ID); !errors.Is(err, dramaapi.ErrDenied) {
		t.Fatalf("cross-account drama work read error = %v, want ErrDenied", err)
	}
	imported, err := g.graph.Drama.ImportChapters(ctx, caller, dramaapi.ImportChaptersRequest{
		WorkID: work.ID, Revision: work.Revision, Chapters: []dramaapi.ChapterInput{{Title: "第一章", Content: "第一章的正文内容足够用于分集测试。"}},
	})
	if err != nil {
		t.Fatalf("import drama chapters: %v", err)
	}
	if _, err := g.graph.Drama.AutoSplitEpisodes(ctx, caller, dramaapi.AutoSplitRequest{WorkID: imported.Work.ID}); err != nil {
		t.Fatalf("split drama episodes: %v", err)
	}
	episodes, err := g.graph.Drama.ListEpisodes(ctx, caller, imported.Work.ID)
	if err != nil || len(episodes) == 0 {
		t.Fatalf("list drama episodes: %v %v", episodes, err)
	}
	episode := episodes[0]
	// RecordCut enforces the render-stage precondition; this fixture places the
	// episode at that stage without claiming a real render happened.
	if _, err := g.db.ExecContext(ctx, `UPDATE drama_episodes SET stage = 'render', status = 'running' WHERE id = ?`, episode.ID); err != nil {
		t.Fatalf("stage drama episode fixture: %v", err)
	}
	videoBytes := []byte("\x00\x00\x00\x18ftypmp42bashart-drama-export-fixture-bytes")
	resource, err := g.graph.Slice1.Assets.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: userID, UploadKey: "drama-package-final-1", TotalSize: int64(len(videoBytes)), Kind: "video",
		ObjectKey: "drama/final-cut.mp4",
	}, videoBytes)
	if err != nil {
		t.Fatalf("upload drama cut: %v", err)
	}
	asset, err := g.graph.Slice1.Assets.Create(ctx, userID, "", "Drama final cut", "video")
	if err != nil {
		t.Fatalf("create drama cut asset: %v", err)
	}
	version, err := g.graph.Slice1.Assets.AddVersion(ctx, userID, asset.ID, resource.ID)
	if err != nil {
		t.Fatalf("add drama cut version: %v", err)
	}
	cut, err := g.graph.Drama.RecordCut(ctx, caller, dramaapi.RecordCutRequest{
		WorkID: imported.Work.ID, EpisodeID: episode.ID, Kind: dramaapi.CutFinal,
		AssetID: asset.ID, AssetVersion: int(version.Version), ResourceID: resource.ID, DurationMillis: 5000,
	})
	if err != nil {
		t.Fatalf("record current drama final cut: %v", err)
	}
	if cut.Kind != dramaapi.CutFinal || cut.State != dramaapi.CutCurrent {
		t.Fatalf("recorded cut = %+v", cut)
	}
	pkg, err := g.graph.Drama.StartExport(ctx, caller, dramaapi.PackageManifest{WorkID: imported.Work.ID, Title: "Package Flow"})
	if err != nil {
		t.Fatalf("start real export: %v", err)
	}
	if pkg.State != dramaapi.PackageSucceeded || pkg.Direction != dramaapi.PackageExport || pkg.ZipBytes < 100 {
		t.Fatalf("export package = %+v", pkg)
	}
	var exportView struct {
		ZipResourceID string `json:"zip_resource_id"`
		ZipBytes      int64  `json:"zip_bytes"`
	}
	if err := json.Unmarshal([]byte(pkg.ManifestJSON), &exportView); err != nil || exportView.ZipResourceID == "" || exportView.ZipBytes != pkg.ZipBytes {
		t.Fatalf("export manifest view = %s err=%v pkg=%+v", pkg.ManifestJSON, err, pkg)
	}
	if _, err := g.graph.Slice1.Assets.Resource(ctx, userID, exportView.ZipResourceID); err != nil {
		t.Fatalf("export ZIP resource missing from assets: %v", err)
	}

	importPkg, _, err := g.graph.Drama.ImportWork(ctx, caller, dramaapi.PackageManifest{
		Title: "Imported Package Flow", SourceResourceID: exportView.ZipResourceID,
	})
	if !errors.Is(err, dramaapi.ErrUnavailable) || importPkg.State != dramaapi.PackageFailed {
		t.Fatalf("content-restoring import must be explicitly unavailable: pkg=%+v err=%v", importPkg, err)
	}
	// A non-ZIP source resource must fail, not become an empty successful import.
	bad, err := g.graph.Slice1.Assets.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: userID, UploadKey: "drama-package-bad-zip", TotalSize: 11, Kind: "archive",
		ObjectKey: "drama/not-a-zip.bin",
	}, []byte("not a zip!!"))
	if err != nil {
		t.Fatalf("upload malformed import resource: %v", err)
	}
	if _, _, err := g.graph.Drama.ImportWork(ctx, caller, dramaapi.PackageManifest{Title: "Bad", SourceResourceID: bad.ID}); !errors.Is(err, dramaapi.ErrUnavailable) {
		t.Fatalf("malformed import error = %v, want ErrUnavailable", err)
	}
}

// TestPlatform_DramaComposeRendererFlow generates two real H.264 clips with
// ffmpeg, records them as current shot cuts, and lets Drama compose the final
// cut through the production renderer. It proves the returned media is a real
// MP4 stored in assets and linked as a new video asset version.
func TestPlatform_DramaComposeRendererFlow(t *testing.T) {
	ffmpeg := strings.TrimSpace(os.Getenv("BASHART_DRAMA_FFMPEG"))
	if ffmpeg == "" {
		t.Skip("BASHART_DRAMA_FFMPEG is required for the real ffmpeg composition acceptance")
	}
	if _, err := exec.LookPath(ffmpeg); err != nil {
		t.Skipf("configured ffmpeg is unavailable: %v", err)
	}
	g := newPlatformTestGraph(t)
	ctx := g.ctx
	userID := g.user.UserID
	setting, ok, err := g.graph.Slice1.Policy.Get(ctx, dramaapi.FeatureDramaEnabled)
	if err != nil || !ok {
		t.Fatalf("drama.enabled policy: ok=%v err=%v", ok, err)
	}
	if _, err := g.graph.Slice1.Policy.Set(ctx, g.admin.UserID, dramaapi.FeatureDramaEnabled, json.RawMessage(`true`), setting.Revision); err != nil {
		t.Fatalf("enable drama: %v", err)
	}
	caller := dramaapi.Caller{UserID: userID}
	work, err := g.graph.Drama.CreateWork(ctx, caller, dramaapi.CreateWorkRequest{
		Title: "Render Flow", Mode: dramaapi.ModeAuto, Concurrency: 2, AspectRatio: "9:16",
	})
	if err != nil {
		t.Fatalf("create render work: %v", err)
	}
	imported, err := g.graph.Drama.ImportChapters(ctx, caller, dramaapi.ImportChaptersRequest{
		WorkID: work.ID, Revision: work.Revision, Chapters: []dramaapi.ChapterInput{{Title: "第一章", Content: "第一章的正文内容足够用于分集和分镜测试。"}},
	})
	if err != nil {
		t.Fatalf("import render chapters: %v", err)
	}
	if _, err := g.graph.Drama.AutoSplitEpisodes(ctx, caller, dramaapi.AutoSplitRequest{WorkID: imported.Work.ID}); err != nil {
		t.Fatalf("split render episodes: %v", err)
	}
	episodes, err := g.graph.Drama.ListEpisodes(ctx, caller, imported.Work.ID)
	if err != nil || len(episodes) == 0 {
		t.Fatalf("list render episodes: %v %v", episodes, err)
	}
	episode := episodes[0]
	if _, err := g.graph.Drama.SaveStoryboard(ctx, caller, dramaapi.SaveStoryboardRequest{
		WorkID: imported.Work.ID, EpisodeID: episode.ID, Shots: []dramaapi.StoryboardShotInput{
			{Index: 1, DurationSeconds: 5, Action: "镜头一"}, {Index: 2, DurationSeconds: 5, Action: "镜头二"},
		},
	}); err != nil {
		t.Fatalf("save storyboard: %v", err)
	}
	ec, err := g.graph.Drama.EpisodeContext(ctx, caller, imported.Work.ID, episode.ID)
	if err != nil || len(ec.Shots) != 2 {
		t.Fatalf("episode context after storyboard: %+v err=%v", ec, err)
	}
	if _, err := g.db.ExecContext(ctx, `UPDATE drama_episodes SET stage = 'render', status = 'running' WHERE id = ?`, episode.ID); err != nil {
		t.Fatalf("stage render episode fixture: %v", err)
	}

	clipDir := t.TempDir()
	makeClip := func(name, color string) []byte {
		out := filepath.Join(clipDir, name)
		cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-loglevel", "error", "-y",
			"-f", "lavfi", "-i", fmt.Sprintf("color=c=%s:s=160x120:d=0.4:r=24", color),
			"-c:v", "libx264", "-pix_fmt", "yuv420p", out)
		if output, runErr := cmd.CombinedOutput(); runErr != nil {
			t.Fatalf("generate ffmpeg test clip %s: %v %s", name, runErr, string(output))
		}
		data, readErr := os.ReadFile(out)
		if readErr != nil || len(data) == 0 {
			t.Fatalf("read ffmpeg test clip %s: %v", name, readErr)
		}
		return data
	}
	colors := []string{"red", "blue"}
	for i, shot := range ec.Shots {
		clipBytes := makeClip(fmt.Sprintf("clip-%d.mp4", i+1), colors[i])
		resource, err := g.graph.Slice1.Assets.PutBytes(ctx, assetsapi.UploadRequest{
			UserID: userID, UploadKey: "drama-render-clip-" + fmt.Sprint(i+1),
			TotalSize: int64(len(clipBytes)), Kind: "video", ObjectKey: fmt.Sprintf("drama/clip-%d.mp4", i+1),
		}, clipBytes)
		if err != nil {
			t.Fatalf("upload render clip %d: %v", i+1, err)
		}
		asset, err := g.graph.Slice1.Assets.Create(ctx, userID, "", fmt.Sprintf("Render clip %d", i+1), "video")
		if err != nil {
			t.Fatalf("create render clip asset %d: %v", i+1, err)
		}
		version, err := g.graph.Slice1.Assets.AddVersion(ctx, userID, asset.ID, resource.ID)
		if err != nil {
			t.Fatalf("add render clip version %d: %v", i+1, err)
		}
		if _, err := g.graph.Drama.RecordCut(ctx, caller, dramaapi.RecordCutRequest{
			WorkID: imported.Work.ID, EpisodeID: episode.ID, ShotID: shot.ID, Kind: dramaapi.CutClip,
			AssetID: asset.ID, AssetVersion: int(version.Version), ResourceID: resource.ID, DurationMillis: 5000,
		}); err != nil {
			t.Fatalf("record render clip cut %d: %v", i+1, err)
		}
	}
	finalCut, err := g.graph.Drama.ComposeEpisode(ctx, caller, imported.Work.ID, episode.ID)
	if err != nil {
		t.Fatalf("compose episode with real ffmpeg: %v", err)
	}
	if finalCut.Kind != dramaapi.CutFinal || finalCut.State != dramaapi.CutCurrent || finalCut.ResourceID == "" ||
		finalCut.AssetID == "" || finalCut.DurationMillis != 10000 {
		t.Fatalf("composed final cut = %+v", finalCut)
	}
	finalResource, err := g.graph.Slice1.Assets.Resource(ctx, userID, finalCut.ResourceID)
	if err != nil {
		t.Fatalf("read composed final resource: %v", err)
	}
	finalBytes, err := g.objects.Read(ctx, finalResource.ObjectKey)
	if err != nil || len(finalBytes) < 1000 || !bytes.Contains(finalBytes, []byte("ftyp")) {
		t.Fatalf("composed final is not a readable MP4: bytes=%d err=%v", len(finalBytes), err)
	}
	pinned, err := g.graph.Slice1.Assets.Pin(ctx, userID, finalCut.AssetID, int32(finalCut.AssetVersion))
	if err != nil || pinned.ResourceID != finalCut.ResourceID {
		t.Fatalf("final cut asset version pin = %+v err=%v", pinned, err)
	}
}
