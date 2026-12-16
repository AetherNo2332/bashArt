package assembly_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/big"
	"net/http"
	"net/http/httptest"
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
		Name: "M1 Critique Text Upstream", BaseURL: upstream.URL, APIKey: "test-key", Enabled: true,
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
	resource, err := g.graph.Slice1.Assets.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: userID, UploadKey: "critique-image-1", TotalSize: int64(imageBytes.Len()), Kind: "image",
		ObjectKey: "critique/image.png",
	}, imageBytes.Bytes())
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
