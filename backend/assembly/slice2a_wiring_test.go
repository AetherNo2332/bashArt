package assembly_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"bashart/backend/assembly"
	"bashart/backend/capability/audit/api"
	billingapi "bashart/backend/capability/billing/api"
	channeladmin "bashart/backend/capability/channeladmin"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	channeladmincontract "bashart/backend/capability/channeladmin/api/contracttest"
	channeladminstore "bashart/backend/capability/channeladmin/store"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
	"bashart/backend/capability/generation"
	generationapi "bashart/backend/capability/generation/api"
	generationcontract "bashart/backend/capability/generation/api/contracttest"
	logicalmodel "bashart/backend/capability/logicalmodel"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	logicalmodelcontract "bashart/backend/capability/logicalmodel/api/contracttest"
	logicalmodelstore "bashart/backend/capability/logicalmodel/store"
	"bashart/backend/capability/protocol"
	protocolapi "bashart/backend/capability/protocol/api"
	protocolcontract "bashart/backend/capability/protocol/api/contracttest"
	"bashart/backend/capability/provider"
	providerapi "bashart/backend/capability/provider/api"
	providercontract "bashart/backend/capability/provider/api/contracttest"
	"bashart/backend/foundation/outbound"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

func slice2ASQLite(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "slice2a.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(context.Background(), db); err != nil {
		t.Fatalf("migrate 00001..00008: %v", err)
	}
	return db
}

func slice2ASeqIDs() func() (string, error) {
	var n atomic.Int64
	return func() (string, error) {
		return fmt.Sprintf("00000000-0000-7000-8000-%012d", n.Add(1)), nil
	}
}

type slice2AAuditSink struct {
	recorder api.Recorder
}

func (s slice2AAuditSink) Record(ctx context.Context, actor, action, targetType, targetID, summary string, metadata map[string]string) error {
	return s.recorder.Append(ctx, api.Entry{
		ActorUserID: actor, Action: action, TargetType: targetType, TargetID: targetID,
		Summary: summary, Metadata: metadata,
	})
}

func (s slice2AAuditSink) RecordTx(ctx context.Context, txn tx.Tx, actor, action, targetType, targetID, summary string, metadata map[string]string) error {
	return s.recorder.AppendTx(ctx, txn, api.Entry{
		ActorUserID: actor, Action: action, TargetType: targetType, TargetID: targetID,
		Summary: summary, Metadata: metadata,
	})
}

type slice2AFetch struct {
	client *outbound.Client
}

func (f slice2AFetch) Do(ctx context.Context, request providerapi.FetchRequest) (providerapi.FetchResponse, error) {
	var body io.Reader
	if request.Body != nil {
		body = strings.NewReader(string(request.Body))
	}
	httpRequest, err := http.NewRequestWithContext(ctx, request.Method, request.URL, body)
	if err != nil {
		return providerapi.FetchResponse{}, err
	}
	for key, value := range request.Headers {
		httpRequest.Header.Set(key, value)
	}
	response, err := f.client.Do(ctx, httpRequest)
	if err != nil {
		return providerapi.FetchResponse{}, err
	}
	headers := make(map[string]string, len(response.Header))
	for key, values := range response.Header {
		headers[key] = strings.Join(values, ", ")
	}
	return providerapi.FetchResponse{Status: response.Status, Headers: headers, Body: response.Body}, nil
}

// TestSlice2A_ContractSuites proves every new capability's consumer-side
// contract suite runs from the assembly package.
func TestSlice2A_ContractSuites(t *testing.T) {
	t.Run("channeladmin", func(t *testing.T) {
		channeladmincontract.Run(t, channeladmin.New, func(m *channeladmin.Module) channeladmincontract.Bundle {
			return channeladmincontract.Bundle{Directory: m, Admin: m, CallLogger: m, Credentials: m}
		})
	})
	t.Run("logicalmodel", func(t *testing.T) {
		logicalmodelcontract.Run(t, logicalmodel.New, func(m *logicalmodel.Module) logicalmodelcontract.Bundle {
			return logicalmodelcontract.Bundle{Directory: m, Admin: m, Router: m, Groups: m, Rules: m, Attempts: m}
		})
	})
	t.Run("protocol", func(t *testing.T) {
		protocolcontract.Run(t, protocol.New)
	})
	t.Run("provider", func(t *testing.T) {
		providercontract.Run(t, provider.New)
	})
	t.Run("generation", func(t *testing.T) {
		generationcontract.Run(t, generation.New)
	})
}

// TestSlice2A_EndToEndWiringWithSlice1 constructs Slice 1 over the same real
// SQLite schema and wires the five new capabilities through their real stores:
// channel -> logical model/revision/route -> protocol/provider -> generation
// -> mock upstream create + asynchronous poll.
func TestSlice2A_EndToEndWiringWithSlice1(t *testing.T) {
	ctx := context.Background()
	db := slice2ASQLite(t)
	newID := slice2ASeqIDs()
	fixedNow := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

	// Real Slice 1 graph over the same SQLite database: audit/billing/identity/
	// assets are the existing implementations, not test doubles.
	slice1Deps := testDeps(t)
	slice1Deps.DB = db
	slice1Deps.SkipPolicySeed = false
	slice1Deps.SQLDialect = "sqlite"
	slice1Deps.NewID = newID
	slice1Deps.Now = func() time.Time { return fixedNow }
	slice1, err := assembly.BuildSlice1(slice1Deps)
	if err != nil {
		t.Fatalf("build slice1: %v", err)
	}
	if slice1.Audit == nil || slice1.Billing == nil || slice1.Identity == nil || slice1.Assets == nil {
		t.Fatalf("slice1 graph incomplete: %+v", slice1)
	}
	// Billing pure quote adapter remains the single pricing implementation.
	one := int64(1)
	quote, err := slice1.Billing.Quote(ctx, billingQuoteRequest(one))
	if err != nil || quote.Microcredits <= 0 {
		t.Fatalf("billing quote through Slice1: %+v err=%v", quote, err)
	}
	// Identity adapter on the real schema: register creates a principal/session.
	session, err := slice1.Identity.Register(ctx, "slice2a_admin", "slice2a@example.com", "correct-horse", "Slice 2A")
	if err != nil {
		t.Fatalf("identity register through Slice1: %v", err)
	}
	if principal, err := slice1.Identity.TaskPrincipal(ctx, session.UserID); err != nil || principal.UserID != session.UserID {
		t.Fatalf("identity principal adapter: %+v err=%v", principal, err)
	}
	// Storage-quota adapter reads through the same real schema.
	if _, err := slice1.StorageQuota.Status(ctx, session.UserID); err != nil {
		t.Fatalf("storage quota adapter: %v", err)
	}

	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb handle: %v", err)
	}
	channelStore, err := channeladminstore.New(channeladminstore.Deps{DB: handle})
	if err != nil {
		t.Fatal(err)
	}
	logicalStore, err := logicalmodelstore.New(logicalmodelstore.Deps{DB: handle})
	if err != nil {
		t.Fatal(err)
	}

	// Mock Ark-compatible upstream with role-aware create and two poll steps.
	var upstreamMu sync.Mutex
	var createBody map[string]any
	var createAuth string
	var pollCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v3/contents/generations/tasks":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			upstreamMu.Lock()
			createBody = body
			createAuth = r.Header.Get("Authorization")
			upstreamMu.Unlock()
			_, _ = w.Write([]byte(`{"id":"provider-task-1","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/contents/generations/tasks/provider-task-1":
			if r.Header.Get("Authorization") != "Bearer test-secret" {
				http.Error(w, `{"error":"missing upstream credential"}`, http.StatusUnauthorized)
				return
			}
			if pollCalls.Add(1) == 1 {
				_, _ = w.Write([]byte(`{"id":"provider-task-1","status":"running"}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":"provider-task-1","status":"completed","content":{"video_url":"https://cdn.example/result.mp4"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client, err := outbound.New(outbound.Deps{Policy: outbound.Policy{
		AllowPrivate: true, AllowInsecure: true, MaxBodyBytes: 64 << 20, Timeout: 5 * time.Minute,
	}})
	if err != nil {
		t.Fatal(err)
	}

	auditSink := slice2AAuditSink{recorder: slice1.Audit}
	channelMod, err := channeladmin.New(channeladminapi.Deps{
		Store: channelStore, Audit: auditSink, Now: func() time.Time { return fixedNow }, NewID: newID,
		AllowInsecureBaseURL: true,
	})
	if err != nil {
		t.Fatalf("channeladmin new: %v", err)
	}
	logicalMod, err := logicalmodel.New(logicalmodelapi.Deps{
		Store: logicalStore, Audit: auditSink, Channels: assembly.NewLogicalModelChannelAccess(channelMod),
		Now: func() time.Time { return fixedNow }, NewID: newID,
		GroupUsers:    slice2AGroupUserCounter{},
		DefaultStore:  logicalStore,
		ValidateModel: func(context.Context, string, string) (bool, error) { return true, nil },
	})
	if err != nil {
		t.Fatalf("logicalmodel new: %v", err)
	}
	providerMod, err := provider.New(providerapi.Deps{Fetch: slice2AFetch{client: client}})
	if err != nil {
		t.Fatalf("provider new: %v", err)
	}
	protocolMod, err := protocol.New(protocolapi.Deps{Adapters: providerMod.Adapters()})
	if err != nil {
		t.Fatalf("protocol new: %v", err)
	}
	generationMod, err := generation.New(generationapi.Deps{})
	if err != nil {
		t.Fatalf("generation new: %v", err)
	}

	// channeladmin -> logicalmodel: one system channel with an explicit model.
	channel, err := channelMod.CreateChannel(ctx, session.UserID, channeladminapi.ChannelWrite{
		Name: "Mock Ark", BaseURL: strings.Replace(server.URL, "127.0.0.1", "localhost", 1), APIKey: "test-secret", Enabled: true,
		Models: []string{}, RetiredModels: []string{},
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	channelModel, err := channelMod.SaveChannelModel(ctx, session.UserID, channeladminapi.ChannelModelWrite{
		ChannelID: channel.ID, ModelKey: "video-ark-1", ProviderModelKey: "video-ark-1",
		Capability: "video", Protocol: "video.ark", Enabled: true, PriceConfigured: true,
	})
	if err != nil {
		t.Fatalf("save channel model: %v", err)
	}
	credentials, err := channelMod.Credentials(ctx, channel.ID)
	if err != nil || credentials.APIKey != "test-secret" {
		t.Fatalf("protected credential adapter: %+v err=%v", credentials, err)
	}
	if err := channelMod.Log(ctx, channeladminapi.ApiCallLog{
		Status: "ok", ChannelID: channel.ID, Model: "video-ark-1", HTTPStatus: 200,
		ErrorSummary: "https://api.example.com/v1?api_key=do-not-store token=hidden",
	}); err != nil {
		t.Fatalf("call log: %v", err)
	}

	// logicalmodel: immutable revision, price SKU, default group, route.
	model, err := logicalMod.CreateModel(ctx, session.UserID, logicalmodelapi.LogicalModel{
		Code: "video-logical", Name: "Video Logical", Capability: "video", Enabled: true,
	})
	if err != nil {
		t.Fatalf("create logical model: %v", err)
	}
	spec := generationapi.CapabilitySpec{
		Version: 1, Capability: "video",
		Operations: []string{"text_to_video", "image_to_video", "reference_to_video"},
		Inputs:     map[string]generationapi.InputConstraint{"image": {Min: 0, Max: 3}},
		Options: map[string]generationapi.OptionConstraint{
			"videoSeconds": {Min: float64Pointer(1), Max: float64Pointer(8), Step: float64Pointer(1)},
		},
		Resolutions: []generationapi.ResolutionPreset{{Name: "1080p", Width: 1920, Height: 1080}, {Name: "720p", Width: 1280, Height: 720}},
	}
	specJSON, _ := json.Marshal(spec)
	revision, err := logicalMod.PublishRevision(ctx, session.UserID, model.ID, json.RawMessage(specJSON), json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("publish revision: %v", err)
	}
	if _, err := logicalMod.SavePriceSKU(ctx, session.UserID, logicalmodelapi.PriceSKU{
		LogicalModelRevisionID: revision.ID, Code: "video-1080p", Name: "1080p", SelectorKey: `{"resolution":"1080p"}`,
		Selector: json.RawMessage(`{"resolution":"1080p"}`), BillingMode: "unit", UnitPriceMicrocredits: 1000, Enabled: true,
	}); err != nil {
		t.Fatalf("save price sku: %v", err)
	}
	if _, err := logicalMod.Create(ctx, session.UserID, logicalmodelapi.UserGroup{
		Code: "default", Name: "Default", RatioBasisPoints: 10000, PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000,
		AllChannels: true, ModelOverrides: []logicalmodelapi.GroupOverride{},
	}); err != nil {
		t.Fatalf("create default group: %v", err)
	}
	if _, err := logicalMod.SaveRoute(ctx, session.UserID, logicalmodelapi.Route{
		LogicalModelRevisionID: revision.ID, ChannelModelID: channelModel.ID, Enabled: true, Priority: 10, Weight: 100,
	}); err != nil {
		t.Fatalf("save route: %v", err)
	}
	resolved, err := logicalMod.Resolve(ctx, model.ID, "default", 7)
	if err != nil {
		t.Fatalf("resolve route: %v", err)
	}
	if resolved.ChannelID != channel.ID || resolved.ChannelModelID != channelModel.ID || resolved.Revision.ID != revision.ID {
		t.Fatalf("resolved route = %+v", resolved)
	}
	if multiplier, err := logicalMod.EffectiveMultiplier(ctx, "default", "video-logical"); err != nil || multiplier != 10000 {
		t.Fatalf("group multiplier = %d err=%v", multiplier, err)
	}
	if credits, err := logicalMod.ConvertPrice(ctx, "default", 1_000_000, "USD", "video-logical"); err != nil || credits != 7_000_000 {
		t.Fatalf("group currency conversion = %d err=%v", credits, err)
	}

	// generation GEN-01..03 + fail-closed profile freeze.
	refs, err := generationMod.ParseReferences([]byte(`{"referenceImages":[{"resourceId":"first","role":"first-frame"},{"resourceId":"last","role":"last-frame"},{"resourceId":"style","role":"reference"}]}`))
	if err != nil || len(refs) != 3 {
		t.Fatalf("parse task references = %+v err=%v", refs, err)
	}
	if refs[0].Role != "first_frame" || refs[1].Role != "last_frame" || generationMod.ReferenceGroupKey(refs[2]) != "referenceImages" {
		t.Fatalf("role-aware refs = %+v", refs)
	}
	derived, err := generationMod.DeriveVideoOperation(refs, spec.Operations)
	if err != nil || derived != "reference_to_video" {
		t.Fatalf("derived reference+frames = %q err=%v", derived, err)
	}
	frameOnly, err := generationMod.DeriveVideoOperation(refs[:2], []string{"image_to_video"})
	if err != nil || frameOnly != "image_to_video" {
		t.Fatalf("derived frame-only = %q err=%v", frameOnly, err)
	}
	frozen, err := generationMod.Freeze(&spec, generationapi.SubmissionRequest{
		Capability: "video", Model: "video-ark-1", Operation: "image_to_video", Resolution: "1080p",
		Width: 1930, Height: 1086,
		References: []generationapi.ReferenceInput{{Kind: "image", Role: "first_frame", ID: "first"}, {Kind: "image", Role: "last_frame", ID: "last"}},
		Options:    map[string]any{"videoSeconds": 5},
	}, int64(spec.Version))
	if err != nil || frozen.Resolution != "1080p" || frozen.PixelCount != int64(1930*1086) || frozen.Fingerprint == "" {
		t.Fatalf("freeze submission = %+v err=%v", frozen, err)
	}
	if _, err := generationMod.Freeze(&spec, generationapi.SubmissionRequest{
		Capability: "video", Model: "video-ark-1", Operation: "image_to_video", Resolution: "1080p", Width: 2400, Height: 1350,
	}, 1); err == nil {
		t.Fatal("resolution drift beyond 2.5% was accepted")
	}
	if _, err := generationMod.Freeze(nil, generationapi.SubmissionRequest{Capability: "video", Model: "m"}, 1); err == nil {
		t.Fatal("missing capability profile was accepted (fail-open)")
	}

	// provider adapter from the explicit protocol registry.
	adapter, ok := protocolMod.Resolve("video.ark")
	if !ok {
		t.Fatal("video.ark adapter was not explicitly registered")
	}
	createSpec, err := adapter.BuildCreate(ctx, protocolapi.RequestContext{BaseURL: channel.BaseURL, Request: protocolapi.GenerationRequest{
		Capability: protocolapi.CapabilityVideo, Model: "video-ark-1", Prompt: "walk forward",
		Images: []protocolapi.MediaReference{
			{Kind: "image", Role: "first_frame", URL: "https://cdn.example/first.png"},
			{Kind: "image", Role: "last_frame", URL: "https://cdn.example/last.png"},
		},
		Duration: 5, Resolution: "1080p",
	}})
	if err != nil {
		t.Fatalf("build ark create: %v", err)
	}
	bodyJSON, _ := json.Marshal(createSpec.Body)
	for _, want := range []string{"https://cdn.example/first.png", "https://cdn.example/last.png", "first_frame", "last_frame"} {
		if !strings.Contains(string(bodyJSON), want) {
			t.Fatalf("role-aware create body missing %q: %s", want, bodyJSON)
		}
	}
	if createSpec.Path != "/api/v3/contents/generations/tasks" {
		t.Fatalf("create path = %q", createSpec.Path)
	}
	extraHeaders := map[string]string{"Authorization": "Bearer " + credentials.APIKey}
	wireResult, err := providerMod.ExecuteProtocol(ctx, channel.BaseURL, createSpec, extraHeaders)
	if err != nil {
		t.Fatalf("execute create: %v", err)
	}
	created, err := adapter.ParseCreate(ctx, wireResult.Body)
	if err != nil || created.Status != protocolapi.StatusPending || created.TaskID != "provider-task-1" {
		t.Fatalf("parse create = %+v err=%v", created, err)
	}
	upstreamMu.Lock()
	if createAuth != "Bearer test-secret" || createBody["model"] != "video-ark-1" {
		t.Fatalf("upstream create saw auth=%q body=%+v", createAuth, createBody)
	}
	upstreamMu.Unlock()

	// Durable attempt journal: ambiguous submission -> accepted; recovery skips create.
	attempt, err := logicalMod.Start(ctx, logicalmodelapi.RouteAttempt{
		ID: "attempt-1", TaskID: "task-1", RouteRun: 0, AttemptNumber: 1,
		LogicalModelID: resolved.LogicalModel.ID, LogicalModelRevisionID: resolved.Revision.ID,
		RouteID: resolved.Route.ID, ChannelModelID: resolved.ChannelModelID, ChannelID: resolved.ChannelID,
		StartedAt: fixedNow,
	})
	if err != nil {
		t.Fatalf("start attempt: %v", err)
	}
	if _, err := logicalMod.Advance(ctx, attempt.ID, logicalmodelapi.DispatchSubmissionUnknown, "", "", ""); err != nil {
		t.Fatalf("mark submission unknown: %v", err)
	}
	if _, err := logicalMod.Advance(ctx, attempt.ID, logicalmodelapi.DispatchAccepted, created.TaskID, "", ""); err != nil {
		t.Fatalf("mark accepted: %v", err)
	}
	recovered, skipCreate, err := logicalMod.Recover(ctx, "task-1", 0, 2)
	if err != nil || !skipCreate || recovered.ProviderRequestID != created.TaskID {
		t.Fatalf("recover attempt = %+v skip=%v err=%v", recovered, skipCreate, err)
	}

	// Asynchronous poll closure: provider request id skips create; running then done.
	now := fixedNow
	state := generationMod.StartPolling("video", true, created.TaskID, now)
	if generationMod.ShouldCreate(state) {
		t.Fatal("resumed poll would issue a duplicate create")
	}
	var finalResult *protocolapi.Result
	for step := 0; step < 2; step++ {
		pollSpec, err := adapter.BuildPoll(ctx, protocolapi.PollContext{BaseURL: channel.BaseURL, Model: "video-ark-1", TaskID: created.TaskID})
		if err != nil {
			t.Fatalf("build poll: %v", err)
		}
		pollWire, err := providerMod.ExecuteProtocol(ctx, channel.BaseURL, pollSpec, extraHeaders)
		if err != nil {
			t.Fatalf("execute poll: %v", err)
		}
		polled, err := adapter.ParsePoll(ctx, protocolapi.PollContext{TaskID: created.TaskID}, pollWire.Body)
		if err != nil {
			t.Fatalf("parse poll: %v", err)
		}
		now = now.Add(30 * time.Second)
		state, err = generationMod.ObservePolling(state, generationapi.PollObservation{
			Done: polled.Status == protocolapi.StatusSucceeded, Status: string(polled.Status),
		}, now)
		if err != nil {
			t.Fatalf("observe poll: %v", err)
		}
		if state.Done {
			finalResult = polled.Result
			break
		}
	}
	if !state.Done || state.Status != "succeeded" || finalResult == nil || len(finalResult.Videos) != 1 ||
		finalResult.Videos[0].URL != "https://cdn.example/result.mp4" {
		t.Fatalf("poll closure = state:%+v result:%+v", state, finalResult)
	}
	if pollCalls.Load() != 2 {
		t.Fatalf("upstream poll calls = %d, want 2", pollCalls.Load())
	}

	// Audit adapter proves every management mutation reached Slice 1's ledger.
	entries, total, err := slice1.Audit.Query(ctx, api.Filter{Action: "channel.create", Limit: 10})
	if err != nil || total < 1 || len(entries) == 0 || entries[0].ActorUserID != session.UserID {
		t.Fatalf("audit sink did not reach Slice1 ledger: total=%d entries=%+v err=%v", total, entries, err)
	}
}

func billingQuoteRequest(tokenMicrocredits int64) billingapi.QuoteRequest {
	return billingapi.QuoteRequest{
		Capability: "text", Text: "hello", MaxOutputTokens: 64, MultiplierBPS: 10000, BaseMultiplierBPS: 10000,
		TokenMicrocredits: tokenMicrocredits,
	}
}

func float64Pointer(value float64) *float64 { return &value }

// slice2AGroupUserCounter reports no accounts in any user group so the wiring
// test can exercise the manual default group without an identity store.
type slice2AGroupUserCounter struct{}

func (slice2AGroupUserCounter) CountUsersByGroupCode(context.Context, string) (int, error) {
	return 0, nil
}
