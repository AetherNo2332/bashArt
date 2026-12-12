package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

func TestCreateTaskRouteIdempotencyHeaderAndConflict(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/tasks_idem.db?_journal_mode=WAL&_busy_timeout=5000"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}

	profile := service.DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceOpenAIImage), "gpt-image-2")
	profile.Image.Size = service.ImageSizeConfig{Parameter: "size", Values: []string{"1024x1024"}, Default: "1024x1024"}
	profile.Image.Quality = service.ImageQualityConfig{Supported: false}
	profile.Image.Resolution.Supported = false
	capabilityJSON, _ := json.Marshal(profile)

	for _, row := range []any{
		&model.User{ID: "u-1", Username: "u-1", Role: model.UserRoleUser, Status: model.UserStatusActive},
		&model.AuthSession{ID: "s-1", UserID: "u-1", TokenHash: auth.HashToken("tok-1"), ExpiresAt: time.Now().Add(time.Hour)},
		&model.CreditAccount{UserID: "u-1", AvailableMicrocredits: 10_000_000},
		&model.ModelChannel{ID: "ch-1", Scope: model.ChannelScopeSystem, Enabled: true, Name: "Test", BaseURL: "https://api.example.com/v1", APIKey: "k", APIFormat: "openai"},
		&model.ChannelModel{ID: "cm-1", ChannelID: "ch-1", ModelKey: "gpt-image-2", ProviderModelKey: "gpt-image-2", Capability: "image", Protocol: model.ChannelInterfaceOpenAIImage, CapabilityConfigJSON: string(capabilityJSON), BillingMode: "fixed_request", UnitPriceMicrocredits: 100_000, PriceConfigured: true, Enabled: true},
		&model.ChannelModelPriceTier{ID: "tier-1", ChannelModelID: "cm-1", SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 100_000, PriceConfigured: true, Enabled: true},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	dataDir := t.TempDir()
	svc := bootstrap.New(repository.New(db), dataDir)
	t.Cleanup(func() { _ = svc.Close() })
	prepareHandlerDomains(t, svc, svc.HostRepository(), dataDir)
	previous := runtimeService
	ConfigureRuntime(svc.Platform())
	t.Cleanup(func() { runtimeService = previous })
	router := gin.New()
	RegisterCanvasAPI(router.Group("/api"), testCanvasAPIPorts(t, db, svc, dataDir))

	postTask := func(prompt, key string) *httptest.ResponseRecorder {
		payload := map[string]any{
			"type":   "canvas_image",
			"prompt": prompt,
			"input": map[string]any{
				"mode":   "image",
				"prompt": prompt,
				"config": map[string]any{"channelId": "ch-1", "model": "gpt-image-2", "size": "1024x1024"},
			},
		}
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/tasks", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "s-1.tok-1"})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	w1 := postTask("蓝天白云", "http-idem-1")
	if w1.Code != http.StatusOK {
		t.Fatalf("first POST /api/tasks = %d: %s", w1.Code, w1.Body.String())
	}
	var env1 platformEnvelope[model.Task]
	if err := json.Unmarshal(w1.Body.Bytes(), &env1); err != nil {
		t.Fatal(err)
	}

	w2 := postTask("蓝天白云", "http-idem-1")
	if w2.Code != http.StatusOK {
		t.Fatalf("retry POST /api/tasks = %d: %s", w2.Code, w2.Body.String())
	}
	var env2 platformEnvelope[model.Task]
	if err := json.Unmarshal(w2.Body.Bytes(), &env2); err != nil {
		t.Fatal(err)
	}
	if env2.Data.ID != env1.Data.ID {
		t.Fatalf("retry task ID = %q, want %q", env2.Data.ID, env1.Data.ID)
	}

	w3 := postTask("黑夜星空", "http-idem-1")
	if w3.Code != http.StatusConflict {
		t.Fatalf("conflict POST /api/tasks = %d, want 409: %s", w3.Code, w3.Body.String())
	}
	var env3 platformEnvelope[any]
	if err := json.Unmarshal(w3.Body.Bytes(), &env3); err != nil {
		t.Fatal(err)
	}
	if env3.Reason != "idempotency_conflict" {
		t.Fatalf("conflict reason = %q, want idempotency_conflict", env3.Reason)
	}
}

func TestCreateWorkbenchTaskRouteIdempotencyHeaderAndConflict(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/wb_idem.db?_journal_mode=WAL&_busy_timeout=5000"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}

	profile := service.DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceOpenAIImage), "gpt-image-2")
	profile.Image.Size = service.ImageSizeConfig{Parameter: "size", Values: []string{"1024x1024"}, Default: "1024x1024"}
	profile.Image.Quality = service.ImageQualityConfig{Supported: false}
	profile.Image.Resolution.Supported = false
	capabilityJSON, _ := json.Marshal(profile)

	for _, row := range []any{
		&model.User{ID: "u-1", Username: "u-1", Role: model.UserRoleUser, Status: model.UserStatusActive},
		&model.AuthSession{ID: "s-1", UserID: "u-1", TokenHash: auth.HashToken("tok-1"), ExpiresAt: time.Now().Add(time.Hour)},
		&model.CreditAccount{UserID: "u-1", AvailableMicrocredits: 10_000_000},
		&model.SystemSetting{Key: "feature_availability", ValueJSON: `{"imageWorkbenchEnabled":true}`},
		&model.ModelChannel{ID: "ch-1", Scope: model.ChannelScopeSystem, Enabled: true, Name: "Test", BaseURL: "https://api.example.com/v1", APIKey: "k", APIFormat: "openai"},
		&model.ChannelModel{ID: "cm-1", ChannelID: "ch-1", ModelKey: "gpt-image-2", ProviderModelKey: "gpt-image-2", Capability: "image", Protocol: model.ChannelInterfaceOpenAIImage, CapabilityConfigJSON: string(capabilityJSON), BillingMode: "fixed_request", UnitPriceMicrocredits: 100_000, PriceConfigured: true, Enabled: true},
		&model.ChannelModelPriceTier{ID: "tier-1", ChannelModelID: "cm-1", SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 100_000, PriceConfigured: true, Enabled: true},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	dataDir := t.TempDir()
	svc := bootstrap.New(repository.New(db), dataDir)
	t.Cleanup(func() { _ = svc.Close() })
	prepareHandlerDomains(t, svc, svc.HostRepository(), dataDir)
	previous := runtimeService
	ConfigureRuntime(svc.Platform())
	t.Cleanup(func() { runtimeService = previous })
	router := gin.New()
	RegisterCanvasAPI(router.Group("/api"), testCanvasAPIPorts(t, db, svc, dataDir))

	postWB := func(prompt, key string) *httptest.ResponseRecorder {
		payload := map[string]any{
			"kind":       "image",
			"prompt":     prompt,
			"model":      "gpt-image-2",
			"channelId":  "ch-1",
			"parameters": map[string]any{"size": "1024x1024"},
		}
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/workbench/tasks", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "s-1.tok-1"})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	w1 := postWB("金色沙滩", "wb-hdr-1")
	if w1.Code != http.StatusOK {
		t.Fatalf("first POST /api/workbench/tasks = %d: %s", w1.Code, w1.Body.String())
	}
	var env1 platformEnvelope[model.Task]
	if err := json.Unmarshal(w1.Body.Bytes(), &env1); err != nil {
		t.Fatal(err)
	}
	w2 := postWB("金色沙滩", "wb-hdr-1")
	if w2.Code != http.StatusOK {
		t.Fatalf("retry POST /api/workbench/tasks = %d: %s", w2.Code, w2.Body.String())
	}
	var env2 platformEnvelope[model.Task]
	if err := json.Unmarshal(w2.Body.Bytes(), &env2); err != nil {
		t.Fatal(err)
	}
	if env2.Data.ID != env1.Data.ID {
		t.Fatalf("workbench retry task ID = %q, want %q", env2.Data.ID, env1.Data.ID)
	}
	w3 := postWB("冰川极光", "wb-hdr-1")
	if w3.Code != http.StatusConflict {
		t.Fatalf("workbench conflict = %d, want 409: %s", w3.Code, w3.Body.String())
	}

	// 普通画布 /tasks 不带幂等键也经过 creationPlatform 落入 platform_submissions。
	plainPayload, _ := json.Marshal(map[string]any{
		"type":      "canvas_image",
		"routeKind": "system_channel",
		"prompt":    "普通画布提交",
		"input": map[string]any{
			"mode":   "image",
			"prompt": "普通画布提交",
			"config": map[string]any{"channelId": "ch-1", "model": "gpt-image-2", "size": "1024x1024"},
		},
	})
	plainReq := httptest.NewRequest(http.MethodPost, "/api/tasks", bytes.NewReader(plainPayload))
	plainReq.Header.Set("Content-Type", "application/json")
	plainReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "s-1.tok-1"})
	plainRes := httptest.NewRecorder()
	router.ServeHTTP(plainRes, plainReq)
	if plainRes.Code != http.StatusOK {
		t.Fatalf("plain POST /api/tasks = %d: %s", plainRes.Code, plainRes.Body.String())
	}
	var plainEnv platformEnvelope[model.Task]
	if err := json.Unmarshal(plainRes.Body.Bytes(), &plainEnv); err != nil {
		t.Fatal(err)
	}
	var sub model.PlatformSubmission
	if err := db.Where("task_id = ?", plainEnv.Data.ID).First(&sub).Error; err != nil {
		t.Fatalf("expected PlatformSubmission for POST /api/tasks task %q: %v", plainEnv.Data.ID, err)
	}

	// 未显式声明 routeKind=workflow 时拒绝通过 interfaceType 隐式走工作流。
	implicitWorkflow, _ := json.Marshal(map[string]any{
		"type":   "canvas_image",
		"prompt": "隐式工作流",
		"input": map[string]any{
			"mode":   "image",
			"prompt": "隐式工作流",
			"config": map[string]any{"interfaceType": "runninghub-workflow-image", "baseUrl": "https://api.example.com", "apiKey": "rh-key", "workflowId": "wf-1"},
		},
	})
	wfReq := httptest.NewRequest(http.MethodPost, "/api/tasks", bytes.NewReader(implicitWorkflow))
	wfReq.Header.Set("Content-Type", "application/json")
	wfReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "s-1.tok-1"})
	wfRes := httptest.NewRecorder()
	router.ServeHTTP(wfRes, wfReq)
	if wfRes.Code != http.StatusBadRequest {
		t.Fatalf("implicit workflow POST /api/tasks = %d, want 400: %s", wfRes.Code, wfRes.Body.String())
	}
}
