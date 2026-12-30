package assembly_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/assembly"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	identityapi "bashart/backend/capability/identity/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/outbound"
	"bashart/backend/foundation/toolapi"
	"bashart/backend/migrations"
	workbenchapi "bashart/backend/modules/workbench/api"

	_ "modernc.org/sqlite"
)

type e2eClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *e2eClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *e2eClock) Set(t time.Time) {
	c.mu.Lock()
	c.now = t
	c.mu.Unlock()
}

type e2eJSONClient struct {
	base   string
	client *http.Client
}

func (c *e2eJSONClient) do(t *testing.T, method, path string, body any, want int) []byte {
	t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.client.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	payload, _ := io.ReadAll(response.Body)
	if response.StatusCode != want {
		t.Fatalf("%s %s status=%d want=%d body=%s", method, path, response.StatusCode, want, payload)
	}
	return payload
}

func e2eTaskPrincipal(t *testing.T, identity *identityapi.Principal) taskapi.Principal {
	t.Helper()
	if identity == nil {
		t.Fatal("nil identity principal")
	}
	// taskapi.Principal and identityapi.Principal are the same alias
	// (foundation/identity.Principal): no projection needed.
	return *identity
}

func TestWorkbench_RealHTTP_SQLite_EndToEnd(t *testing.T) {
	ctx := context.Background()
	// The session cookie writer projects MaxAge with the real clock, so a fixed
	// clock in the past would make the cookie expire after one second on slow
	// (for example -race) runs. Start from the real time and keep all later
	// business-clock moves relative to it.
	t0 := time.Now().UTC().Truncate(time.Second)
	clock := &e2eClock{now: t0}

	// Mock upstream: OpenAI image create, Ark async video create + two polls, and
	// media downloads. The failing video model returns a terminal failed create.
	imageBody := []byte("\x89PNG\r\n\x1a\nimage-bytes")
	videoBody := []byte("\x00\x00\x00\x18ftypmp42video-bytes")
	var (
		mu             sync.Mutex
		pollCount      int
		createCalls    int
		failedModelHit int
		authOK         = true
		upstream       *httptest.Server
	)
	upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/files/") {
			w.Header().Set("Content-Type", "application/octet-stream")
			if strings.HasSuffix(r.URL.Path, ".png") {
				w.Header().Set("Content-Type", "image/png")
				_, _ = w.Write(imageBody)
			} else {
				w.Header().Set("Content-Type", "video/mp4")
				_, _ = w.Write(videoBody)
			}
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			authOK = false
			http.Error(w, `{"error":"bad credential"}`, http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/images/generations":
			createCalls++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["model"] != "mock-image" {
				http.Error(w, `{"error":"wrong model"}`, http.StatusBadRequest)
				return
			}
			_, _ = fmt.Fprintf(w, `{"data":[{"url":"http://%s/files/image.png"}]}`, r.Host)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v3/contents/generations/tasks":
			createCalls++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["model"] == "mock-video-fail" {
				failedModelHit++
				// Accepted first so billing moves to running; the failure is
				// reported by polling. The 40-minute auto-refund cutoff then
				// governs the running order.
				_, _ = w.Write([]byte(`{"id":"vid-fail-1","status":"queued"}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":"vid-ok-1","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/contents/generations/tasks/vid-fail-1":
			_, _ = w.Write([]byte(`{"id":"vid-fail-1","status":"failed","message":"upstream refusal"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/contents/generations/tasks/vid-ok-1":
			pollCount++
			if pollCount == 1 {
				_, _ = w.Write([]byte(`{"id":"vid-ok-1","status":"running"}`))
				return
			}
			_, _ = fmt.Fprintf(w, `{"id":"vid-ok-1","status":"completed","content":{"video_url":"http://%s/files/result.mp4"}}`, r.Host)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	dbPath := filepath.Join(t.TempDir(), "w1-e2e.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("migrations.Apply: %v", err)
	}

	objects := newMemObjects()
	policy := outbound.Policy{AllowPrivate: true, AllowInsecure: true, MaxBodyBytes: 64 << 20, Timeout: 5 * time.Minute}
	outboundClient, err := outbound.New(outbound.Deps{Policy: policy})
	if err != nil {
		t.Fatal(err)
	}
	deps := assembly.WorkbenchDeps{
		Slice1: assembly.Slice1Deps{
			DB: db, SQLDialect: "sqlite", KV: newMemKV(), Now: clock.Now, NewID: slice2ASeqIDs(),
			Assets: assembly.AssetsDeps{Objects: objects, Local: objects, SealKey: bytes.Repeat([]byte("s"), 32)},
			Identity: assembly.IdentityDeps{
				Providers: []identityapi.OAuthProvider{{
					Name: "test-oidc", AuthorizeURL: "https://id.example.com/authorize",
					TokenURL: "https://id.example.com/token", UserInfoURL: "https://id.example.com/userinfo",
					RedirectURL: "https://app.example.com/callback", ClientID: "cid", ClientSecret: "csecret", Scopes: "openid",
				}},
				Scopes:    []string{"user", "asset", "audit", "settings", "workbench"},
				GrantKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
				Outbound:  outboundClient,
			},
			Billing: assembly.BillingDeps{Provider: "test-provider"},
		},
		AllowInsecureChannelBaseURL: true,
		WorkerID:                    "worker-e2e",
		WorkerLease:                 10 * time.Minute,
		PollInterval:                time.Millisecond,
		PollTimeout:                 30 * time.Second,
	}
	graph, err := assembly.BuildPlatform(assembly.PlatformDeps{Workbench: deps})
	if err != nil {
		t.Fatalf("BuildWorkbench: %v", err)
	}
	httpServer := httptest.NewServer(graph.Routes)
	defer httpServer.Close()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	apiClient := &e2eJSONClient{base: httpServer.URL, client: &http.Client{Jar: jar, Timeout: 20 * time.Second}}

	// Register + login are real HTTP calls; the first account is the administrator.
	registerBody := apiClient.do(t, http.MethodPost, "/identity/register", map[string]any{
		"username": "adminuser", "email": "admin@example.com", "password": "correct-horse", "display_name": "Admin",
		"accepted_terms": true,
	}, http.StatusCreated)
	var registered struct {
		UserID string `json:"user_id"`
	}
	_ = json.Unmarshal(registerBody, &registered)
	apiClient.do(t, http.MethodPost, "/identity/login", map[string]any{
		"login": "adminuser", "password": "correct-horse",
	}, http.StatusOK)
	profileBody := apiClient.do(t, http.MethodGet, "/identity/profile", nil, http.StatusOK)
	if err := json.Unmarshal(profileBody, &registered); err != nil || registered.UserID == "" {
		t.Fatalf("profile response=%s err=%v", profileBody, err)
	}
	adminID := registered.UserID

	// The workbench and per-capability switches are explicit policysettings
	// rows. Each seeded row starts closed at revision 1 and is opened by an
	// administrator here.
	enableSetting := func(key string) {
		t.Helper()
		setting, ok, err := graph.Slice1.Policy.Get(ctx, key)
		if err != nil {
			t.Fatalf("read setting %s: %v", key, err)
		}
		revision := int64(0)
		if ok {
			revision = setting.Revision
		}
		if _, err := graph.Slice1.Policy.Set(ctx, adminID, key, json.RawMessage("true"), revision); err != nil {
			t.Fatalf("enable setting %s: %v", key, err)
		}
	}
	enableSetting(policysettingsapi.KeyWorkbenchEnabled)
	enableSetting(policysettingsapi.KeyWorkbenchImageEnabled)
	enableSetting(policysettingsapi.KeyWorkbenchVideoEnabled)
	enableSetting(policysettingsapi.KeyAutoRefundEnabled)

	// System channel + protocols (channeladmin) and logical routes (logicalmodel).
	channel, err := graph.ChannelAdmin.CreateChannel(ctx, adminID, channeladminapi.ChannelWrite{
		Name: "Mock W1 Upstream", BaseURL: strings.Replace(upstream.URL, "127.0.0.1", "localhost", 1), APIKey: "test-key", Enabled: true,
		Models: []string{}, RetiredModels: []string{},
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	imageChannelModel, err := graph.ChannelAdmin.SaveChannelModel(ctx, adminID, channeladminapi.ChannelModelWrite{
		ChannelID: channel.ID, ModelKey: "mock-image", ProviderModelKey: "mock-image",
		Capability: "image", Protocol: "image.openai", Enabled: true, PriceConfigured: true,
	})
	if err != nil {
		t.Fatalf("save image channel model: %v", err)
	}
	videoChannelModel, err := graph.ChannelAdmin.SaveChannelModel(ctx, adminID, channeladminapi.ChannelModelWrite{
		ChannelID: channel.ID, ModelKey: "mock-video", ProviderModelKey: "mock-video",
		Capability: "video", Protocol: "video.ark", Enabled: true, PriceConfigured: true,
	})
	if err != nil {
		t.Fatalf("save video channel model: %v", err)
	}
	failChannelModel, err := graph.ChannelAdmin.SaveChannelModel(ctx, adminID, channeladminapi.ChannelModelWrite{
		ChannelID: channel.ID, ModelKey: "mock-video-fail", ProviderModelKey: "mock-video-fail",
		Capability: "video", Protocol: "video.ark", Enabled: true, PriceConfigured: true,
	})
	if err != nil {
		t.Fatalf("save failing channel model: %v", err)
	}
	if _, err := graph.LogicalModel.Create(ctx, adminID, logicalmodelapi.UserGroup{
		Code: "default", Name: "Default", RatioBasisPoints: 10000, PointsPerUSD: 7000000,
		PointsPerCNY: 1000000, AllChannels: true, ModelOverrides: []logicalmodelapi.GroupOverride{},
	}); err != nil {
		t.Fatalf("create default group: %v", err)
	}
	imageSpec, _ := json.Marshal(map[string]any{
		"version": 1, "capability": "image", "operations": []string{"text_to_image"},
		"inputs":      map[string]any{"image": map[string]any{"min": 0, "max": 4}},
		"resolutions": []any{map[string]any{"name": "1024x1024", "width": 1024, "height": 1024}},
	})
	videoSpec, _ := json.Marshal(map[string]any{
		"version": 1, "capability": "video", "operations": []string{"text_to_video", "image_to_video", "reference_to_video"},
		"inputs":      map[string]any{"image": map[string]any{"min": 0, "max": 3}},
		"options":     map[string]any{"videoSeconds": map[string]any{"min": 1, "max": 8, "step": 1}},
		"resolutions": []any{map[string]any{"name": "720p", "width": 1280, "height": 720}},
	})
	createLogical := func(code, capability string, spec []byte, channelModelID string, unit, outputToken int64) logicalmodelapi.LogicalModel {
		t.Helper()
		model, err := graph.LogicalModel.CreateModel(ctx, adminID, logicalmodelapi.LogicalModel{
			Code: code, Name: code, Capability: capability, Enabled: true,
		})
		if err != nil {
			t.Fatalf("create logical model %s: %v", code, err)
		}
		revision, err := graph.LogicalModel.PublishRevision(ctx, adminID, model.ID, json.RawMessage(spec), json.RawMessage(`{}`))
		if err != nil {
			t.Fatalf("publish revision %s: %v", code, err)
		}
		billingMode := "token"
		if capability == "image" {
			billingMode = "fixed"
		}
		if _, err := graph.LogicalModel.SavePriceSKU(ctx, adminID, logicalmodelapi.PriceSKU{
			LogicalModelRevisionID: revision.ID, Code: code + "-default", Name: "default",
			SelectorKey: "{}", Selector: json.RawMessage(`{}`), BillingMode: billingMode, UnitPriceMicrocredits: unit,
			OutputTokenPriceMicrocredits: outputToken, Enabled: true,
		}); err != nil {
			t.Fatalf("save price sku %s: %v", code, err)
		}
		if _, err := graph.LogicalModel.SaveRoute(ctx, adminID, logicalmodelapi.Route{
			LogicalModelRevisionID: revision.ID, ChannelModelID: channelModelID, Enabled: true, Priority: 10, Weight: 100,
		}); err != nil {
			t.Fatalf("save route %s: %v", code, err)
		}
		return model
	}
	imageModel := createLogical("image-logical", "image", imageSpec, imageChannelModel.ID, 1000, 0)
	createLogical("video-logical", "video", videoSpec, videoChannelModel.ID, 0, 1)
	createLogical("video-fail-logical", "video", videoSpec, failChannelModel.ID, 0, 1)

	// Admin tool maintenance is real HTTP and goes through the injected admin gate.
	saveTool := func(body map[string]any) workbenchapi.Tool {
		t.Helper()
		raw := apiClient.do(t, http.MethodPost, "/api/workbench/admin/tools", body, http.StatusCreated)
		var tool workbenchapi.Tool
		if err := json.Unmarshal(raw, &tool); err != nil || tool.ID == "" {
			t.Fatalf("tool response=%s err=%v", raw, err)
		}
		return tool
	}
	imageTool := saveTool(map[string]any{
		"kind": "image", "name": "Image Tool", "enabled": true,
		"capability_json": `{"capability":"image","operation":"text_to_image","options":[],"reference_slots":[]}`,
	})
	videoTool := saveTool(map[string]any{
		"kind": "video", "name": "Video Tool", "enabled": true,
		"capability_json": `{"capability":"video","operation":"","options":["videoSeconds"],"reference_slots":[{"key":"first","kind":"image","roles":["first_frame"]},{"key":"ref","kind":"image","roles":["reference"]}]}`,
	})
	toolsRaw := apiClient.do(t, http.MethodGet, "/api/workbench/tools", nil, http.StatusOK)
	if !strings.Contains(string(toolsRaw), imageTool.ID) || !strings.Contains(string(toolsRaw), videoTool.ID) {
		t.Fatalf("public tools list missing saved tools: %s", toolsRaw)
	}

	// Recharge via an administrator redeem batch, then redeem it as the user over HTTP.
	batchRaw := apiClient.do(t, http.MethodPost, "/billing/admin/redeem-batches",
		map[string]any{"microcredits": 1_000_000, "count": 1, "note": "w1 e2e"}, http.StatusOK)
	var redeemBatch struct {
		Batch struct {
			Codes []string `json:"Codes"`
		} `json:"batch"`
	}
	if err := json.Unmarshal(batchRaw, &redeemBatch); err != nil || len(redeemBatch.Batch.Codes) != 1 {
		t.Fatalf("redeem batch response=%s err=%v", batchRaw, err)
	}
	apiClient.do(t, http.MethodPost, "/billing/redeem",
		map[string]any{"code": redeemBatch.Batch.Codes[0]}, http.StatusOK)
	if account, err := graph.Slice1.Billing.Account(ctx, adminID); err != nil || account.AvailableMicrocredits != 1_000_000 {
		t.Fatalf("account after redeem=%+v err=%v", account, err)
	}
	apiClient.do(t, http.MethodGet, "/billing/account", nil, http.StatusOK)

	identityPrincipal, err := graph.Slice1.Identity.TaskPrincipal(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	taskPrincipal := e2eTaskPrincipal(t, &identityPrincipal)
	quote, err := graph.Task.QuoteTask(ctx, taskPrincipal,
		taskapi.Target{Kind: "workbench", ID: adminID},
		taskapi.Intent{Capability: "video", Model: "video-logical", Prompt: "quote only", Resolution: "720p",
			Options: map[string]any{"videoSeconds": 5}})
	if err != nil || quote.AmountMicrocredits <= 0 {
		t.Fatalf("QuoteTask = %+v err=%v", quote, err)
	}
	videoCharge := quote.AmountMicrocredits
	if account, _ := graph.Slice1.Billing.Account(ctx, adminID); account.ReservedMicrocredits != 0 {
		t.Fatalf("QuoteTask wrote a reservation: %+v", account)
	}

	submit := func(body map[string]any, want int) workbenchapi.Result {
		t.Helper()
		raw := apiClient.do(t, http.MethodPost, "/api/workbench/tasks", body, want)
		var result workbenchapi.Result
		if err := json.Unmarshal(raw, &result); err != nil || result.TaskID == "" {
			t.Fatalf("submit response=%s err=%v", raw, err)
		}
		return result
	}
	imageRequest := map[string]any{
		"kind": "image", "tool_id": imageTool.ID, "prompt": "a watercolor cat",
		"model": "image-logical", "idempotency_key": "image-idem-1",
	}
	imageA := submit(imageRequest, http.StatusCreated)
	imageAReplay := submit(imageRequest, http.StatusOK)
	if !imageAReplay.Replayed || imageAReplay.TaskID != imageA.TaskID {
		t.Fatalf("image replay=%+v first=%+v", imageAReplay, imageA)
	}
	conflictingImage := map[string]any{
		"kind": "image", "tool_id": imageTool.ID, "prompt": "a different cat",
		"model": "image-logical", "idempotency_key": "image-idem-1",
	}
	rawConflict := apiClient.do(t, http.MethodPost, "/api/workbench/tasks", conflictingImage, http.StatusConflict)
	if !strings.Contains(string(rawConflict), "fingerprint") {
		t.Fatalf("expected fingerprint conflict, got %s", rawConflict)
	}
	batchRequest := map[string]any{
		"kind": "image", "tool_id": imageTool.ID, "prompt": "a batch cat", "model": "image-logical",
		"batch": map[string]any{"id": "batch-image-001", "index": 0, "count": 2},
	}
	imageB := submit(batchRequest, http.StatusCreated)
	if replay := submit(batchRequest, http.StatusOK); !replay.Replayed || replay.TaskID != imageB.TaskID {
		t.Fatalf("batch replay=%+v first=%+v", replay, imageB)
	}
	conflictingBatch := map[string]any{
		"kind": "image", "tool_id": imageTool.ID, "prompt": "a changed batch cat", "model": "image-logical",
		"batch": map[string]any{"id": "batch-image-001", "index": 0, "count": 2},
	}
	rawBatchConflict := apiClient.do(t, http.MethodPost, "/api/workbench/tasks", conflictingBatch, http.StatusConflict)
	if !strings.Contains(string(rawBatchConflict), "batch_conflict") {
		t.Fatalf("expected batch conflict, got %s", rawBatchConflict)
	}
	videoRequest := map[string]any{
		"kind": "video", "tool_id": videoTool.ID, "prompt": "rolling ocean waves", "model": "video-logical",
		"resolution": "720p", "parameters": map[string]any{"videoSeconds": 5},
		"batch": map[string]any{"id": "batch-video-001", "index": 0, "count": 2},
	}
	videoOK := submit(videoRequest, http.StatusCreated)
	failingVideo := submit(map[string]any{
		"kind": "video", "tool_id": videoTool.ID, "prompt": "failing waves", "model": "video-fail-logical",
		"resolution": "720p", "parameters": map[string]any{"videoSeconds": 5}, "idempotency_key": "video-fail-1",
	}, http.StatusCreated)

	// Worker claims, fences, calls provider, polls, stores media and settles.
	processed := 0
	for i := 0; i < 20; i++ {
		ok, err := graph.Worker.RunOnce(ctx)
		if err != nil {
			t.Fatalf("worker RunOnce: %v", err)
		}
		if !ok {
			break
		}
		processed++
	}
	if processed != 4 {
		t.Fatalf("worker processed %d tasks, want 4", processed)
	}
	mu.Lock()
	if !authOK || createCalls != 4 || pollCount < 2 || failedModelHit != 1 {
		t.Fatalf("upstream calls authOK=%v create=%d polls=%d fail=%d", authOK, createCalls, pollCount, failedModelHit)
	}
	mu.Unlock()

	// task.Snapshot is the single read model; billing and produced assets agree.
	imageSnapshot, err := graph.Task.Snapshot(ctx, taskPrincipal, imageA.TaskID)
	if err != nil {
		t.Fatalf("image snapshot: %v", err)
	}
	if imageSnapshot.Execution.Status != "succeeded" || imageSnapshot.Execution.Progress != 100 ||
		imageSnapshot.Billing.Status != "settled" || imageSnapshot.Billing.Amount != 1000 ||
		imageSnapshot.Billing.Charged != 1000 || imageSnapshot.Billing.Refunded != 0 ||
		len(imageSnapshot.Resources) != 1 || imageSnapshot.Resources[0].Kind != "image" || len(imageSnapshot.Actions) == 0 {
		t.Fatalf("image snapshot inconsistent: %+v", imageSnapshot)
	}
	videoSnapshot, err := graph.Task.Snapshot(ctx, taskPrincipal, videoOK.TaskID)
	if err != nil {
		t.Fatalf("video snapshot: %v", err)
	}
	if videoSnapshot.Execution.Status != "succeeded" || videoSnapshot.Billing.Status != "settled" ||
		videoSnapshot.Billing.Amount != videoCharge || videoSnapshot.Billing.Charged != videoCharge ||
		len(videoSnapshot.Resources) != 1 || videoSnapshot.Resources[0].Kind != "video" {
		t.Fatalf("video snapshot inconsistent: %+v (expected charge %d)", videoSnapshot, videoCharge)
	}
	failedBeforeRefund, err := graph.Task.Snapshot(ctx, taskPrincipal, failingVideo.TaskID)
	if err != nil {
		t.Fatalf("failed snapshot before refund: %v", err)
	}
	if failedBeforeRefund.Execution.Status != "failed" || failedBeforeRefund.Billing.Status != "running" ||
		failedBeforeRefund.Billing.Charged != 0 || failedBeforeRefund.Billing.Refunded != 0 {
		t.Fatalf("failed snapshot before refund unexpected: %+v", failedBeforeRefund)
	}
	quotaStatus, err := graph.Slice1.StorageQuota.Status(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	wantUsed := int64(2*len(imageBody) + len(videoBody))
	if quotaStatus.UsedBytes != wantUsed {
		t.Fatalf("asset used bytes=%d want %d", quotaStatus.UsedBytes, wantUsed)
	}
	listedRaw := apiClient.do(t, http.MethodGet, "/api/workbench/tasks?limit=20&offset=0", nil, http.StatusOK)
	var listed struct {
		Items []workbenchapi.TaskItem `json:"items"`
		Total int                     `json:"total"`
	}
	if err := json.Unmarshal(listedRaw, &listed); err != nil || listed.Total != 4 || len(listed.Items) != 4 {
		t.Fatalf("workbench task list total=%d items=%d err=%v body=%s", listed.Total, len(listed.Items), err, listedRaw)
	}

	// Failure refund respects the 40 minute cutoff and is cumulative-exact.
	accountBefore, err := graph.Slice1.Billing.Account(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	clock.Set(t0.Add(39 * time.Minute))
	applied, err := graph.Worker.ProcessRefunds(ctx)
	if err != nil || applied != 0 {
		t.Fatalf("refund before 40m cutoff applied=%d err=%v", applied, err)
	}
	clock.Set(t0.Add(41 * time.Minute))
	applied, err = graph.Worker.ProcessRefunds(ctx)
	if err != nil || applied != 1 {
		t.Fatalf("refund after 40m cutoff applied=%d err=%v", applied, err)
	}
	refundedSnapshot, err := graph.Task.Snapshot(ctx, taskPrincipal, failingVideo.TaskID)
	if err != nil {
		t.Fatalf("failed snapshot after refund: %v", err)
	}
	if refundedSnapshot.Billing.Status != "refunded" || refundedSnapshot.Billing.Charged != 0 ||
		refundedSnapshot.Billing.Refunded != refundedSnapshot.Billing.Amount ||
		refundedSnapshot.Billing.Refunded != videoCharge {
		t.Fatalf("refunded snapshot inconsistent: %+v", refundedSnapshot)
	}
	accountAfter, err := graph.Slice1.Billing.Account(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	wantSpent := int64(2000) + videoCharge
	if accountAfter.ReservedMicrocredits != 0 ||
		accountAfter.AvailableMicrocredits != accountBefore.AvailableMicrocredits-videoCharge {
		// Before the refund, the failed hold is still reserved: after refund its
		// full amount comes back to available and reserved reaches zero.
		wantAvailable := int64(1_000_000) - wantSpent
		if accountAfter.AvailableMicrocredits != wantAvailable {
			t.Fatalf("account after refund=%+v want available %d", accountAfter, wantAvailable)
		}
	}
	applied, err = graph.Worker.ProcessRefunds(ctx)
	if err != nil || applied != 0 {
		t.Fatalf("second refund scan over-refunded: applied=%d err=%v", applied, err)
	}
	accountAgain, _ := graph.Slice1.Billing.Account(ctx, adminID)
	if accountAgain.AvailableMicrocredits != accountAfter.AvailableMicrocredits ||
		accountAgain.ReservedMicrocredits != accountAfter.ReservedMicrocredits {
		t.Fatalf("second refund scan moved money: before=%+v after=%+v", accountAfter, accountAgain)
	}

	t.Run("Home single media through registered tools", func(t *testing.T) {
		statusProvider := func(id string) (string, error) {
			_, provider, err := graph.AgentToolCatalog().Resolve("workbench.generation.status", 1)
			if err != nil {
				return "", err
			}
			raw, _ := json.Marshal(map[string]string{"task_id": id})
			result, err := provider.Invoke(ctx, toolapi.Call{Name: "workbench.generation.status", Caller: toolapi.PrincipalView{UserID: adminID}, Run: toolapi.RunRef{ScopeType: "home", ScopeID: "self", Surface: "agent", RunID: "media-run"}, Args: raw})
			if err != nil {
				return "", err
			}
			var response struct{ Status string }
			err = json.Unmarshal([]byte(result.Content[0].Text), &response)
			return response.Status, err
		}
		if _, err := statusProvider(imageA.TaskID); err == nil {
			t.Fatal("Home exposed a manual workbench task")
		}
		for _, tc := range []struct {
			kind, model, res string
			duration         int
			price            int64
		}{
			{"image", "image-logical", "1024x1024", 0, 1000}, {"video", "video-logical", "720p", 5, videoCharge},
		} {
			name := toolapi.Name("workbench." + tc.kind + ".generate")
			spec, provider, err := graph.AgentToolCatalog().Resolve(name, 1)
			if err != nil || !spec.Write || spec.Approval != toolapi.ApprovalAlways {
				t.Fatalf("missing approved write %s: %v", name, err)
			}
			args := map[string]any{"model": tc.model, "prompt": "blue ocean", "resolution": tc.res}
			if tc.duration > 0 {
				args["duration_seconds"] = tc.duration
			}
			raw, _ := json.Marshal(args)
			call := toolapi.Call{Name: name, Caller: toolapi.PrincipalView{UserID: adminID}, Run: toolapi.RunRef{ScopeType: "home", ScopeID: "self", Surface: "agent", RunID: "media-run"}, IdemKey: "home-test-" + tc.kind, Args: raw}
			read := func(tool toolapi.Name, params map[string]any) string {
				t.Helper()
				spec, reader, err := graph.AgentToolCatalog().Resolve(tool, 1)
				if err != nil || spec.Write {
					t.Fatalf("read tool %s: %v", tool, err)
				}
				query := call
				query.Name, query.IdemKey = tool, ""
				query.Args, _ = json.Marshal(params)
				res, err := reader.Invoke(ctx, query)
				if err != nil || len(res.Content) != 1 {
					t.Fatalf("read %s: %v", tool, err)
				}
				return res.Content[0].Text
			}
			if models := read("workbench.generation.models", map[string]any{"kind": tc.kind}); !strings.Contains(models, tc.model) {
				t.Fatalf("missing %s in %s", tc.model, models)
			}
			args["kind"] = tc.kind
			var quote workbenchapi.AgentQuote
			if err := json.Unmarshal([]byte(read("workbench.generation.quote", args)), &quote); err != nil || quote.AmountMicrocredits != tc.price {
				t.Fatalf("quote %+v: %v", quote, err)
			}
			outside := call
			outside.Run.ScopeType = "platform"
			if _, err := provider.(toolapi.ApprovalPreviewer).PreviewApproval(ctx, outside); err == nil {
				t.Fatal("platform/self received Home preview")
			}
			preview, err := provider.(toolapi.ApprovalPreviewer).PreviewApproval(ctx, call)
			if err != nil || preview.MaxChargeMicrocredits != tc.price {
				t.Fatalf("%s preview=%+v err=%v", name, preview, err)
			}
			if _, err := provider.Invoke(ctx, call); err == nil {
				t.Fatal("write accepted without approved cap")
			}
			call.MaxChargeMicrocredits = preview.MaxChargeMicrocredits
			result, err := provider.Invoke(ctx, call)
			if err != nil {
				t.Fatalf("invoke %s: %v", name, err)
			}
			var receipt struct {
				TaskID string `json:"task_id"`
			}
			if err := json.Unmarshal([]byte(result.Content[0].Text), &receipt); err != nil || receipt.TaskID == "" {
				t.Fatal("missing task receipt", err)
			}
			if s, err := statusProvider(receipt.TaskID); err != nil || s != "queued" {
				t.Fatalf("initial status %s: %v", s, err)
			}
			if ok, err := graph.Worker.RunOnce(ctx); !ok || err != nil {
				t.Fatalf("worker: %v", err)
			}
			if s, err := statusProvider(receipt.TaskID); err != nil || s != "succeeded" {
				t.Fatalf("final status %s: %v", s, err)
			}
			snap, err := graph.Task.Snapshot(ctx, taskPrincipal, receipt.TaskID)
			if err != nil || snap.Application != "home" || snap.Billing.Charged != tc.price || len(snap.Resources) != 1 || snap.Resources[0].Kind != tc.kind {
				t.Fatalf("incorrect %s output %v", tc.kind, err)
			}
		}
	})
	// Hard negative: a missing idempotency record refuses retry cap instead of nil.
	if _, err := graph.Task.ApplyRetryCap(ctx, adminID, "missing-task", "missing-order", 100); err == nil {
		t.Fatal("ApplyRetryCap accepted a task without a record")
	}

	// Hard negative: FenceClaimed never returns fenced=false. A broken binding is
	// an error and releases the lease back to the queue.
	negSubmit := map[string]any{
		"kind": "image", "tool_id": imageTool.ID, "prompt": "a fence test cat",
		"model": "image-logical", "idempotency_key": "fence-neg-1",
	}
	negResult := submit(negSubmit, http.StatusCreated)
	claim, err := graph.Task.ClaimScoped(ctx, "workbench", "", "", "fence-worker", time.Minute)
	if err != nil || claim.Task.TaskID == "" {
		t.Fatalf("claim for fence negative: %+v err=%v", claim, err)
	}
	if claim.Task.TaskID != negResult.TaskID {
		// The oldest queued task should be the just-submitted negative one; if a
		// prior task somehow remained queued this assertion exposes it.
		t.Fatalf("claimed %s, want %s", claim.Task.TaskID, negResult.TaskID)
	}
	if _, err := db.ExecContext(ctx, `UPDATE task_control_bindings SET epoch = epoch + 5 WHERE task_id = ?`, claim.Task.TaskID); err != nil {
		t.Fatal(err)
	}
	if _, err := graph.Task.FenceClaimed(ctx, claim.Task.TaskID, "fence-worker"); err == nil {
		t.Fatal("FenceClaimed accepted a mismatched binding epoch")
	}
	var negStatus, negLeaseOwner string
	var negLeaseExpires sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT status, lease_owner, lease_expires_at FROM tasks WHERE id = ?`, claim.Task.TaskID).
		Scan(&negStatus, &negLeaseOwner, &negLeaseExpires); err != nil {
		t.Fatal(err)
	}
	if negStatus != "queued" || negLeaseOwner != "" || negLeaseExpires.Valid {
		t.Fatalf("failed fence did not release lease: status=%s owner=%q expires=%v", negStatus, negLeaseOwner, negLeaseExpires)
	}

	// Final cross-check: snapshot billing is the durable billing order.
	orderRead, err := graph.Slice1.Billing.Order(ctx, videoSnapshot.Billing.OrderID)
	if err != nil || orderRead.Status != "settled" ||
		orderRead.ActualMicrocredits != videoCharge ||
		orderRead.ReservedMicrocredits != videoCharge {
		t.Fatalf("durable order disagrees with snapshot: order=%+v err=%v", orderRead, err)
	}
	_ = imageModel
}

// TestWorkbench_SQLite_CostSnapshotWiring pins the end-to-end cost chain over
// the real graph: preflight freezes the selector facts, reserve freezes the
// channeladmin cost snapshot, the image worker settles the delivered count, and
// an unconfigured cost tier leaves every cost line unknown without blocking the
// reserve.
func TestWorkbench_SQLite_CostSnapshotWiring(t *testing.T) {
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Second)
	clock := &e2eClock{now: t0}
	imageBody := []byte("\x89PNG\r\n\x1a\ncost-image-bytes")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/files/") {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(imageBody)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			http.Error(w, `{"error":"bad credential"}`, http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/v1/images/generations" {
			_, _ = fmt.Fprintf(w, `{"data":[{"url":"http://%s/files/a.png"},{"url":"http://%s/files/b.png"}]}`, r.Host, r.Host)
			return
		}
		http.NotFound(w, r)
	}))
	defer upstream.Close()

	dbPath := filepath.Join(t.TempDir(), "cost-wiring.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("migrations.Apply: %v", err)
	}
	objects := newMemObjects()
	outboundClient, err := outbound.New(outbound.Deps{Policy: outbound.Policy{
		AllowPrivate: true, AllowInsecure: true, MaxBodyBytes: 64 << 20, Timeout: 5 * time.Minute,
	}})
	if err != nil {
		t.Fatal(err)
	}
	graph, err := assembly.BuildWorkbench(assembly.WorkbenchDeps{
		Slice1: assembly.Slice1Deps{
			DB: db, SQLDialect: "sqlite", KV: newMemKV(), Now: clock.Now, NewID: slice2ASeqIDs(),
			Assets: assembly.AssetsDeps{Objects: objects, Local: objects, SealKey: bytes.Repeat([]byte("s"), 32)},
			Identity: assembly.IdentityDeps{
				Providers: []identityapi.OAuthProvider{{
					Name: "test-oidc", AuthorizeURL: "https://id.example.com/authorize",
					TokenURL: "https://id.example.com/token", UserInfoURL: "https://id.example.com/userinfo",
					RedirectURL: "https://app.example.com/callback", ClientID: "cid", ClientSecret: "csecret", Scopes: "openid",
				}},
				Scopes:    []string{"user", "asset", "audit", "settings", "workbench"},
				GrantKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
				Outbound:  outboundClient,
			},
			Billing: assembly.BillingDeps{Provider: "test-provider"},
		},
		AllowInsecureChannelBaseURL: true,
		WorkerID:                    "worker-cost",
		WorkerLease:                 10 * time.Minute,
		PollInterval:                time.Millisecond,
		PollTimeout:                 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("BuildWorkbench: %v", err)
	}
	httpServer := httptest.NewServer(graph.Routes)
	defer httpServer.Close()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	apiClient := &e2eJSONClient{base: httpServer.URL, client: &http.Client{Jar: jar, Timeout: 20 * time.Second}}
	apiClient.do(t, http.MethodPost, "/identity/register", map[string]any{
		"username": "costadmin", "email": "costadmin@example.com", "password": "correct-horse",
		"display_name": "Cost Admin", "accepted_terms": true,
	}, http.StatusCreated)
	apiClient.do(t, http.MethodPost, "/identity/login", map[string]any{
		"login": "costadmin", "password": "correct-horse",
	}, http.StatusOK)
	profileBody := apiClient.do(t, http.MethodGet, "/identity/profile", nil, http.StatusOK)
	var profile struct {
		UserID string `json:"user_id"`
	}
	if err := json.Unmarshal(profileBody, &profile); err != nil || profile.UserID == "" {
		t.Fatalf("profile response=%s err=%v", profileBody, err)
	}
	adminID := profile.UserID
	enableSetting := func(key string) {
		t.Helper()
		setting, ok, err := graph.Slice1.Policy.Get(ctx, key)
		if err != nil {
			t.Fatalf("read setting %s: %v", key, err)
		}
		revision := int64(0)
		if ok {
			revision = setting.Revision
		}
		if _, err := graph.Slice1.Policy.Set(ctx, adminID, key, json.RawMessage("true"), revision); err != nil {
			t.Fatalf("enable setting %s: %v", key, err)
		}
	}
	enableSetting(policysettingsapi.KeyWorkbenchEnabled)
	enableSetting(policysettingsapi.KeyWorkbenchImageEnabled)
	enableSetting(policysettingsapi.KeyWorkbenchVideoEnabled)

	channel, err := graph.ChannelAdmin.CreateChannel(ctx, adminID, channeladminapi.ChannelWrite{
		Name: "Cost Upstream", BaseURL: strings.Replace(upstream.URL, "127.0.0.1", "localhost", 1),
		APIKey: "test-key", Enabled: true, Models: []string{}, RetiredModels: []string{},
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	saveChannelModel := func(modelKey, capability, protocol string) channeladminapi.ChannelModel {
		t.Helper()
		model, err := graph.ChannelAdmin.SaveChannelModel(ctx, adminID, channeladminapi.ChannelModelWrite{
			ChannelID: channel.ID, ModelKey: modelKey, ProviderModelKey: modelKey,
			Capability: capability, Protocol: protocol, Enabled: true, PriceConfigured: true,
		})
		if err != nil {
			t.Fatalf("save channel model %s: %v", modelKey, err)
		}
		return model
	}
	costImageCM := saveChannelModel("mock-image", "image", "image.openai")
	noCostImageCM := saveChannelModel("mock-image-nocost", "image", "image.openai")
	videoCM := saveChannelModel("mock-video", "video", "video.ark")
	if _, err := graph.LogicalModel.Create(ctx, adminID, logicalmodelapi.UserGroup{
		Code: "default", Name: "Default", RatioBasisPoints: 10000, PointsPerUSD: 7000000,
		PointsPerCNY: 1000000, AllChannels: true, ModelOverrides: []logicalmodelapi.GroupOverride{},
	}); err != nil {
		t.Fatalf("create default group: %v", err)
	}
	imageSpec, _ := json.Marshal(map[string]any{
		"version": 1, "capability": "image", "operations": []string{"text_to_image"},
		"inputs":      map[string]any{"image": map[string]any{"min": 0, "max": 4}},
		"options":     map[string]any{"count": map[string]any{"min": 1, "max": 20, "step": 1}},
		"resolutions": []any{map[string]any{"name": "1024x1024", "width": 1024, "height": 1024}},
	})
	videoSpec, _ := json.Marshal(map[string]any{
		"version": 1, "capability": "video", "operations": []string{"text_to_video", "image_to_video", "reference_to_video"},
		"inputs":      map[string]any{"image": map[string]any{"min": 0, "max": 3}},
		"options":     map[string]any{"videoSeconds": map[string]any{"min": 1, "max": 8, "step": 1}},
		"resolutions": []any{map[string]any{"name": "720p", "width": 1280, "height": 720}},
	})
	createLogical := func(code, capability string, spec []byte, channelModelID, billingMode string, unit, outputToken int64) {
		t.Helper()
		model, err := graph.LogicalModel.CreateModel(ctx, adminID, logicalmodelapi.LogicalModel{
			Code: code, Name: code, Capability: capability, Enabled: true,
		})
		if err != nil {
			t.Fatalf("create logical model %s: %v", code, err)
		}
		revision, err := graph.LogicalModel.PublishRevision(ctx, adminID, model.ID, json.RawMessage(spec), json.RawMessage(`{}`))
		if err != nil {
			t.Fatalf("publish revision %s: %v", code, err)
		}
		if _, err := graph.LogicalModel.SavePriceSKU(ctx, adminID, logicalmodelapi.PriceSKU{
			LogicalModelRevisionID: revision.ID, Code: code + "-default", Name: "default",
			SelectorKey: "{}", Selector: json.RawMessage(`{}`), BillingMode: billingMode,
			UnitPriceMicrocredits: unit, OutputTokenPriceMicrocredits: outputToken, Enabled: true,
		}); err != nil {
			t.Fatalf("save price sku %s: %v", code, err)
		}
		if _, err := graph.LogicalModel.SaveRoute(ctx, adminID, logicalmodelapi.Route{
			LogicalModelRevisionID: revision.ID, ChannelModelID: channelModelID, Enabled: true, Priority: 10, Weight: 100,
		}); err != nil {
			t.Fatalf("save route %s: %v", code, err)
		}
	}
	createLogical("image-cost-logical", "image", imageSpec, costImageCM.ID, "fixed", 1000, 0)
	createLogical("image-nocost-logical", "image", imageSpec, noCostImageCM.ID, "fixed", 1000, 0)
	createLogical("video-cost-logical", "video", videoSpec, videoCM.ID, "token", 0, 1)

	if _, err := graph.ChannelAdmin.SavePriceTier(ctx, adminID, channeladminapi.PriceTier{
		ChannelModelID: costImageCM.ID, BillingMode: "fixed",
		Selector: channeladminapi.PriceTierSelector{
			Resolution: "1024x1024", ProviderModelKey: "mock-image", BillingMode: "fixed",
		},
		UnitPriceMicrocredits: 1000, PriceConfigured: true, Enabled: true,
		CostUnitPriceMicrocredits: 400, CostInputTokenPriceMicrocredits: 11,
		CostOutputTokenPriceMicrocredits: 22, CostCachedTokenPriceMicrocredits: 33,
		CostCacheWriteTokenPriceMicrocredits: 44, CostConfigured: true,
	}); err != nil {
		t.Fatalf("save configured image cost tier: %v", err)
	}
	if _, err := graph.ChannelAdmin.SavePriceTier(ctx, adminID, channeladminapi.PriceTier{
		ChannelModelID: noCostImageCM.ID, BillingMode: "fixed",
		Selector: channeladminapi.PriceTierSelector{
			Resolution: "1024x1024", ProviderModelKey: "mock-image-nocost", BillingMode: "fixed",
		},
		UnitPriceMicrocredits: 1000, PriceConfigured: true, Enabled: true,
		CostConfigured: false,
	}); err != nil {
		t.Fatalf("save unconfigured image cost tier: %v", err)
	}
	if _, err := graph.ChannelAdmin.SavePriceTier(ctx, adminID, channeladminapi.PriceTier{
		ChannelModelID: videoCM.ID, BillingMode: "token",
		Selector: channeladminapi.PriceTierSelector{
			Resolution: "720p", VideoSeconds: 5, ProviderModelKey: "mock-video", BillingMode: "token",
		},
		InputTokenPriceMicrocredits: 1, OutputTokenPriceMicrocredits: 1, PriceConfigured: true, Enabled: true,
		CostUnitPriceMicrocredits: 6, CostInputTokenPriceMicrocredits: 7,
		CostOutputTokenPriceMicrocredits: 8, CostCachedTokenPriceMicrocredits: 9,
		CostCacheWriteTokenPriceMicrocredits: 10, CostConfigured: true,
	}); err != nil {
		t.Fatalf("save configured video cost tier: %v", err)
	}

	saveTool := func(body map[string]any) workbenchapi.Tool {
		t.Helper()
		raw := apiClient.do(t, http.MethodPost, "/api/workbench/admin/tools", body, http.StatusCreated)
		var tool workbenchapi.Tool
		if err := json.Unmarshal(raw, &tool); err != nil || tool.ID == "" {
			t.Fatalf("tool response=%s err=%v", raw, err)
		}
		return tool
	}
	imageTool := saveTool(map[string]any{
		"kind": "image", "name": "Cost Image", "enabled": true,
		"capability_json": `{"capability":"image","operation":"text_to_image","options":["count"],"reference_slots":[]}`,
	})
	videoTool := saveTool(map[string]any{
		"kind": "video", "name": "Cost Video", "enabled": true,
		"capability_json": `{"capability":"video","operation":"","options":["videoSeconds"],"reference_slots":[]}`,
	})
	batchRaw := apiClient.do(t, http.MethodPost, "/billing/admin/redeem-batches",
		map[string]any{"microcredits": 2_000_000, "count": 1, "note": "cost wiring"}, http.StatusOK)
	var redeemBatch struct {
		Batch struct {
			Codes []string `json:"Codes"`
		} `json:"batch"`
	}
	if err := json.Unmarshal(batchRaw, &redeemBatch); err != nil || len(redeemBatch.Batch.Codes) != 1 {
		t.Fatalf("redeem batch response=%s err=%v", batchRaw, err)
	}
	apiClient.do(t, http.MethodPost, "/billing/redeem", map[string]any{"code": redeemBatch.Batch.Codes[0]}, http.StatusOK)

	submit := func(body map[string]any) workbenchapi.Result {
		t.Helper()
		raw := apiClient.do(t, http.MethodPost, "/api/workbench/tasks", body, http.StatusCreated)
		var result workbenchapi.Result
		if err := json.Unmarshal(raw, &result); err != nil || result.TaskID == "" {
			t.Fatalf("submit response=%s err=%v", raw, err)
		}
		return result
	}
	costImageTask := submit(map[string]any{
		"kind": "image", "tool_id": imageTool.ID, "prompt": "costed image", "model": "image-cost-logical",
		"resolution": "1024x1024", "parameters": map[string]any{"count": 2}, "idempotency_key": "cost-image-1",
	})
	noCostImageTask := submit(map[string]any{
		"kind": "image", "tool_id": imageTool.ID, "prompt": "unpriced cost image", "model": "image-nocost-logical",
		"resolution": "1024x1024", "idempotency_key": "nocost-image-1",
	})

	processed := 0
	for i := 0; i < 10; i++ {
		ok, err := graph.Worker.RunOnce(ctx)
		if err != nil {
			t.Fatalf("worker RunOnce: %v", err)
		}
		if !ok {
			break
		}
		processed++
	}
	if processed != 2 {
		t.Fatalf("worker processed %d tasks, want 2", processed)
	}

	identityPrincipal, err := graph.Slice1.Identity.TaskPrincipal(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	taskPrincipal := e2eTaskPrincipal(t, &identityPrincipal)
	taskOrderID := func(taskID string) string {
		t.Helper()
		snapshot, err := graph.Task.Snapshot(ctx, taskPrincipal, taskID)
		if err != nil {
			t.Fatalf("task snapshot %s: %v", taskID, err)
		}
		if snapshot.Execution.Status != "succeeded" || snapshot.Billing.Status != "settled" {
			t.Fatalf("task %s snapshot = execution %q billing %q, want succeeded/settled", taskID, snapshot.Execution.Status, snapshot.Billing.Status)
		}
		return snapshot.Billing.OrderID
	}
	costOrderID := taskOrderID(costImageTask.TaskID)
	noCostOrderID := taskOrderID(noCostImageTask.TaskID)
	costOrders, err := graph.Slice1.Billing.OrdersByIDs(ctx, []string{costOrderID})
	if err != nil || len(costOrders) != 1 {
		t.Fatalf("cost order read = %+v err=%v", costOrders, err)
	}
	costOrder := costOrders[0]
	if costOrder.Quantity != 2 || costOrder.ActualQuantity != 2 {
		t.Fatalf("cost order quantities = reserve %d actual %d, want 2/2", costOrder.Quantity, costOrder.ActualQuantity)
	}
	if costOrder.CostUnitPriceMicrocredits == nil || *costOrder.CostUnitPriceMicrocredits != 400 ||
		costOrder.CostInputTokenPriceMicrocredits == nil || *costOrder.CostInputTokenPriceMicrocredits != 11 ||
		costOrder.CostOutputTokenPriceMicrocredits == nil || *costOrder.CostOutputTokenPriceMicrocredits != 22 ||
		costOrder.CostCachedTokenPriceMicrocredits == nil || *costOrder.CostCachedTokenPriceMicrocredits != 33 ||
		costOrder.CostCacheWriteTokenPriceMicrocredits == nil || *costOrder.CostCacheWriteTokenPriceMicrocredits != 44 ||
		costOrder.CostCurrency != "CNY" ||
		costOrder.CostCurrencyRateMicrocredits == nil || *costOrder.CostCurrencyRateMicrocredits != 1_000_000 {
		t.Fatalf("cost order snapshot = %+v", costOrder)
	}
	if costOrder.CostMicrocredits == nil || *costOrder.CostMicrocredits != 800 {
		t.Fatalf("cost order projected cost = %v, want 800 (actual quantity 2 * unit cost 400)", costOrder.CostMicrocredits)
	}

	noCostOrders, err := graph.Slice1.Billing.OrdersByIDs(ctx, []string{noCostOrderID})
	if err != nil || len(noCostOrders) != 1 {
		t.Fatalf("no-cost order read = %+v err=%v", noCostOrders, err)
	}
	noCostOrder := noCostOrders[0]
	if noCostOrder.CostUnitPriceMicrocredits != nil || noCostOrder.CostInputTokenPriceMicrocredits != nil ||
		noCostOrder.CostOutputTokenPriceMicrocredits != nil || noCostOrder.CostCachedTokenPriceMicrocredits != nil ||
		noCostOrder.CostCacheWriteTokenPriceMicrocredits != nil || noCostOrder.CostCurrency != "" ||
		noCostOrder.CostCurrencyRateMicrocredits != nil || noCostOrder.CostMicrocredits != nil {
		t.Fatalf("no-cost order must keep every cost line unknown: %+v", noCostOrder)
	}

	videoTask := submit(map[string]any{
		"kind": "video", "tool_id": videoTool.ID, "prompt": "costed video", "model": "video-cost-logical",
		"resolution": "720p", "parameters": map[string]any{"videoSeconds": 5}, "idempotency_key": "cost-video-1",
	})
	videoSnapshot, err := graph.Task.Snapshot(ctx, taskPrincipal, videoTask.TaskID)
	if err != nil {
		t.Fatalf("video snapshot: %v", err)
	}
	videoOrder, err := graph.Slice1.Billing.Order(ctx, videoSnapshot.Billing.OrderID)
	if err != nil {
		t.Fatalf("video order: %v", err)
	}
	if videoOrder.CostUnitPriceMicrocredits == nil || *videoOrder.CostUnitPriceMicrocredits != 6 ||
		videoOrder.CostInputTokenPriceMicrocredits == nil || *videoOrder.CostInputTokenPriceMicrocredits != 7 ||
		videoOrder.CostOutputTokenPriceMicrocredits == nil || *videoOrder.CostOutputTokenPriceMicrocredits != 8 ||
		videoOrder.CostCachedTokenPriceMicrocredits == nil || *videoOrder.CostCachedTokenPriceMicrocredits != 9 ||
		videoOrder.CostCacheWriteTokenPriceMicrocredits == nil || *videoOrder.CostCacheWriteTokenPriceMicrocredits != 10 ||
		videoOrder.CostCurrency != "CNY" {
		t.Fatalf("video order cost snapshot = %+v, want selector-matched cost legs", videoOrder)
	}
}
