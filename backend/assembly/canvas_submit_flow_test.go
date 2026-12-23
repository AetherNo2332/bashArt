package assembly_test

import (
	"encoding/json"
	"math/big"
	"net/http"
	"testing"

	channeladminapi "bashart/backend/capability/channeladmin/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	taskapi "bashart/backend/capability/task/api"
)

// TestPlatform_CanvasSubmitAndWritebackSQLite drives the canvas submission
// path through the real Platform composition (real SQLite, identity, task
// intake, billing quote, target authorization and the registered canvas result
// sink). Only the terminal completion is injected: the delivery callback is the
// same Router the worker delivers through, mapped onto the canvas Writeback
// façade (Surface=program command + pointer CAS), then read back via HTTP.
func TestPlatform_CanvasSubmitAndWritebackSQLite(t *testing.T) {
	g := newPlatformTestGraph(t)
	userID := g.user.UserID
	adminID := g.admin.UserID

	// A minimal image capability profile: text_to_image with the options the
	// canvas image node always emits (count + ratio), fixed price.
	channel, err := g.graph.ChannelAdmin.CreateChannel(g.ctx, adminID, channeladminapi.ChannelWrite{
		Name: "Canvas Image Upstream", BaseURL: "https://upstream.example.com", APIKey: "test-key", Enabled: true,
		ModelsJSON: "[]", RetiredModelsJSON: "[]",
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if _, err := g.graph.LogicalModel.Create(g.ctx, adminID, logicalmodelapi.UserGroup{
		Code: "default", Name: "Default", RatioBasisPoints: 10000, PointsPerUSD: 7000000,
		PointsPerCNY: 1000000, AllChannels: true, ModelOverridesJSON: "[]",
	}); err != nil {
		t.Fatalf("create default group: %v", err)
	}
	channelModel, err := g.graph.ChannelAdmin.SaveChannelModel(g.ctx, adminID, channeladminapi.ChannelModel{
		ChannelID: channel.ID, ModelKey: "mock-canvas-image", ProviderModelKey: "mock-canvas-image",
		Capability: "image", Protocol: "image.openai", Enabled: true, PriceConfigured: true,
	})
	if err != nil {
		t.Fatalf("save image channel model: %v", err)
	}
	spec, _ := json.Marshal(map[string]any{
		"version": 1, "capability": "image", "operations": []string{"text_to_image"},
		"options": map[string]any{
			"count":      map[string]any{"min": 1, "max": 4},
			"ratio":      map[string]any{"values": []string{"1:1", "16:9"}},
			"sizeSource": map[string]any{"values": []string{"default", "manual", "reference"}},
		},
	})
	model, err := g.graph.LogicalModel.CreateModel(g.ctx, adminID, logicalmodelapi.LogicalModel{
		Code: "canvas-image", Name: "Canvas Image", Capability: "image", Enabled: true, BillingMode: "fixed",
	})
	if err != nil {
		t.Fatalf("create image model: %v", err)
	}
	revision, err := g.graph.LogicalModel.PublishRevision(g.ctx, adminID, model.ID, string(spec), "{}")
	if err != nil {
		t.Fatalf("publish image revision: %v", err)
	}
	if _, err := g.graph.LogicalModel.SavePriceSKU(g.ctx, adminID, logicalmodelapi.PriceSKU{
		LogicalModelRevisionID: revision.ID, Code: "canvas-image-fixed", Name: "default",
		SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "fixed", Enabled: true, UnitPriceMicrocredits: 100,
	}); err != nil {
		t.Fatalf("save image SKU: %v", err)
	}
	if _, err := g.graph.LogicalModel.SaveRoute(g.ctx, adminID, logicalmodelapi.Route{
		LogicalModelRevisionID: revision.ID, ChannelModelID: channelModel.ID, Enabled: true, Priority: 10, Weight: 100,
	}); err != nil {
		t.Fatalf("save image route: %v", err)
	}
	if _, err := g.graph.Slice1.Billing.AdminGrant(g.ctx, adminID, userID, *big.NewInt(100_000_000), "canvas flow"); err != nil {
		t.Fatalf("grant credits: %v", err)
	}
	g.setIntPolicy(t, policysettingsapi.KeyTaskExecutionTimeoutSeconds, 30)

	// 1) Create a canvas and an image node through the real HTTP surface.
	rec := g.request(http.MethodPost, "/api/canvases", g.user.Token, `{"title":"Canvas Flow"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create canvas = %d %s", rec.Code, rec.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode canvas: %v body=%s", err, rec.Body.String())
	}
	canvasID := created["canvasId"].(string)
	base := "/api/canvases/" + canvasID

	rec = g.request(http.MethodPost, base+"/commands", g.user.Token,
		`{"surface":"user","opId":"op-canvas-img-1","baseRevision":0,"creates":[{"type":"image",`+
			`"fields":{"prompt":"a cat on a windowsill","model":"canvas-image","x":0,"y":0}}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("apply image create = %d %s", rec.Code, rec.Body.String())
	}
	var receipt map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &receipt); err != nil {
		t.Fatalf("decode receipt: %v", err)
	}
	changes := receipt["changes"].([]any)
	if len(changes) != 1 {
		t.Fatalf("receipt changes = %v", receipt["changes"])
	}
	nodeID := changes[0].(map[string]any)["nodeId"].(string)

	// 2) Submit through the canvas HTTP surface → real task intake.
	submitBody := `{"nodeId":"` + nodeID + `","idempotencyKey":"canvas-submit-1"}`
	rec = g.request(http.MethodPost, base+"/submissions", g.user.Token, submitBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("canvas submit = %d %s", rec.Code, rec.Body.String())
	}
	var handle taskapi.Handle
	if err := json.Unmarshal(rec.Body.Bytes(), &handle); err != nil {
		t.Fatalf("decode handle: %v body=%s", err, rec.Body.String())
	}
	if handle.TaskID == "" {
		t.Fatalf("submit returned empty task id: %s", rec.Body.String())
	}
	taskID := handle.TaskID

	// The task row carries only generic facts: consumer kind canvas, target
	// canvas, and the opaque business ref minted by the canvas snapshot.
	var consumerKind, targetKind, targetID, businessRef, capability string
	if err := g.db.QueryRowContext(g.ctx,
		`SELECT consumer_kind, target_kind, target_id, business_ref, capability FROM tasks WHERE id = ?`, taskID).
		Scan(&consumerKind, &targetKind, &targetID, &businessRef, &capability); err != nil {
		t.Fatalf("read task row: %v", err)
	}
	wantRef := "cvs1." + canvasID + "." + nodeID + ".0"
	if consumerKind != "canvas" || targetKind != "canvas" || targetID != canvasID || capability != "image" {
		t.Fatalf("task row = consumer=%q target=%s/%s capability=%q", consumerKind, targetKind, targetID, capability)
	}
	if businessRef != wantRef {
		t.Fatalf("task business_ref = %q, want %q", businessRef, wantRef)
	}

	// Idempotent replay returns the same task and creates no second row.
	rec = g.request(http.MethodPost, base+"/submissions", g.user.Token, submitBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("canvas submit replay = %d %s", rec.Code, rec.Body.String())
	}
	var replay taskapi.Handle
	if err := json.Unmarshal(rec.Body.Bytes(), &replay); err != nil || replay.TaskID != taskID {
		t.Fatalf("replay handle = %s err=%v, want task %s", rec.Body.String(), err, taskID)
	}
	var taskCount int
	if err := g.db.QueryRowContext(g.ctx,
		`SELECT COUNT(*) FROM tasks WHERE consumer_kind = 'canvas' AND target_id = ?`, canvasID).Scan(&taskCount); err != nil {
		t.Fatalf("count canvas tasks: %v", err)
	}
	if taskCount != 1 {
		t.Fatalf("canvas tasks after replay = %d, want 1", taskCount)
	}

	// Another user cannot submit against this canvas (target authorization).
	if rec := g.request(http.MethodPost, base+"/submissions", g.other.Token,
		`{"nodeId":"`+nodeID+`","idempotencyKey":"canvas-submit-other"}`); rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
		t.Fatalf("cross-account canvas submit = %d %s", rec.Code, rec.Body.String())
	}

	// 3) Deliver the terminal completion through the registered canvas sink.
	// Task.Router is the same registry the worker delivers from; the sink maps
	// Completion → canvas TaskResult and applies one Surface=program command.
	completion := taskapi.Completion{
		Status: "succeeded", OwnerUserID: userID, BusinessRef: businessRef,
		Resources: []taskapi.Resource{{ID: "asset-out-1", Kind: "image", Role: "output", Name: "generated"}},
	}
	if rec := g.request(http.MethodGet, base, g.user.Token, ""); rec.Code != http.StatusOK {
		t.Fatalf("pre-delivery view = %d %s", rec.Code, rec.Body.String())
	}
	if err := g.graph.TaskSinks.Deliver(g.ctx, "canvas", taskID, completion); err != nil {
		t.Fatalf("deliver canvas completion: %v", err)
	}

	rec = g.request(http.MethodGet, base, g.user.Token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("post-writeback view = %d %s", rec.Code, rec.Body.String())
	}
	var view map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode view: %v", err)
	}
	nodes := view["nodes"].([]any)
	if len(nodes) != 1 {
		t.Fatalf("nodes = %v", view["nodes"])
	}
	runtime := nodes[0].(map[string]any)["runtime"].(map[string]any)
	wantOutputID := "out_" + taskID + "_1"
	if runtime["currentOutputId"] != wantOutputID || runtime["status"] != "succeeded" || runtime["lastTaskId"] != taskID {
		t.Fatalf("runtime after writeback = %v", runtime)
	}
	outputs, ok := runtime["outputs"].([]any)
	if !ok || len(outputs) != 1 {
		t.Fatalf("outputs = %v", runtime["outputs"])
	}
	output := outputs[0].(map[string]any)
	if output["id"] != wantOutputID || output["assetId"] != "asset-out-1" || output["kind"] != "image" {
		t.Fatalf("output = %v", output)
	}

	// 4) Redelivery is idempotent: no duplicated output, same pointer.
	var beforeRevision any
	beforeRevision = view["revision"]
	if err := g.graph.TaskSinks.Deliver(g.ctx, "canvas", taskID, completion); err != nil {
		t.Fatalf("redeliver canvas completion: %v", err)
	}
	rec = g.request(http.MethodGet, base, g.user.Token, "")
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode view after redelivery: %v", err)
	}
	runtime = view["nodes"].([]any)[0].(map[string]any)["runtime"].(map[string]any)
	if len(runtime["outputs"].([]any)) != 1 || runtime["currentOutputId"] != wantOutputID {
		t.Fatalf("redelivery duplicated outputs: %v", runtime)
	}
	if view["revision"] != beforeRevision {
		t.Fatalf("idempotent redelivery advanced revision: %v → %v", beforeRevision, view["revision"])
	}

	// 5) A failed completion for a second (unknown) ref is acknowledged, and a
	// real failure writes status/error without moving the pointer.
	failed := taskapi.Completion{Status: "failed", Error: "upstream exploded", OwnerUserID: userID, BusinessRef: businessRef}
	if err := g.graph.TaskSinks.Deliver(g.ctx, "canvas", "task-failed-1", failed); err != nil {
		t.Fatalf("deliver failed completion: %v", err)
	}
	rec = g.request(http.MethodGet, base, g.user.Token, "")
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode view after failure: %v", err)
	}
	runtime = view["nodes"].([]any)[0].(map[string]any)["runtime"].(map[string]any)
	if runtime["status"] != "failed" || runtime["currentOutputId"] != wantOutputID || len(runtime["outputs"].([]any)) != 1 {
		t.Fatalf("runtime after failed completion = %v", runtime)
	}

	// 6) SSE endpoint is mounted and streams through the real stack: an invalid
	// cursor is rejected before any stream header.
	rec = g.request(http.MethodGet, base+"/changes?after=bogus", g.user.Token, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("changes invalid cursor = %d %s", rec.Code, rec.Body.String())
	}
}
