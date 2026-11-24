package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"yingce/backend/internal/database"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func TestSystemReadinessTracksStartupAndDrain(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: "file:system-status?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	svc := service.New(repository.New(db), t.TempDir())
	status := newSystemStatus(db, svc)
	router := gin.New()
	registerSystemStatusRoutes(router.Group("/api"), status)

	assertStatus(t, router, "/api/health/live", http.StatusOK)
	assertStatus(t, router, "/api/health/ready", http.StatusServiceUnavailable)
	status.markStarted()
	assertStatus(t, router, "/api/health/ready", http.StatusOK)
	status.beginDrain()
	assertStatus(t, router, "/api/health/ready", http.StatusServiceUnavailable)
	assertStatus(t, router, "/api/health/live", http.StatusOK)
}

func TestSystemReadinessRejectsMissingSchemaVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: "file:system-status-schema?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(repository.New(db), t.TempDir())
	status := newSystemStatus(db, svc)
	status.markStarted()
	router := gin.New()
	registerSystemStatusRoutes(router.Group("/api"), status)
	assertStatus(t, router, "/api/health/ready", http.StatusServiceUnavailable)
}

func assertStatus(t *testing.T, handler http.Handler, path string, want int) {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, path, nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != want {
		t.Fatalf("GET %s status = %d, want %d; body=%s", path, recorder.Code, want, recorder.Body.String())
	}
}

// 健康检查必须同时上报主账本与二开独立账本：源站（Studio 生产形态）就是两个都给，
// 只报主账本会让运维以为只有一个账本、也不会发现素材账本落后。
func TestSystemHealthReportsBothLedgers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: "file:system-status-ledgers?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	svc := service.New(repository.New(db), t.TempDir())
	status := newSystemStatus(db, svc)
	status.markStarted()
	router := gin.New()
	registerSystemStatusRoutes(router.Group("/api"), status)

	request := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
	var payload struct {
		Data struct {
			Schema struct {
				Current        int64 `json:"current"`
				Expected       int64 `json:"expected"`
				Ready          bool  `json:"ready"`
				YingceCurrent  int64 `json:"yingceCurrent"`
				YingceExpected int64 `json:"yingceExpected"`
				YingceReady    bool  `json:"yingceReady"`
			} `json:"schema"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	schema := payload.Data.Schema
	if schema.Current != database.CurrentSchemaVersion || schema.Expected != database.CurrentSchemaVersion {
		t.Fatalf("main ledger = %+v", schema)
	}
	if schema.YingceExpected != database.YingceSchemaExpectedVersion() {
		t.Fatalf("yingce expected = %d, want %d", schema.YingceExpected, database.YingceSchemaExpectedVersion())
	}
	if schema.YingceCurrent != schema.YingceExpected || !schema.YingceReady {
		t.Fatalf("yingce ledger not ready after migration: %+v", schema)
	}
}

// 素材账本缺失时要如实报不ready，而不是伪装成就绪。
func TestYingceSchemaStatusReportsMissingLedger(t *testing.T) {
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: "file:yingce-status-missing?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	status, err := database.ReadYingceSchemaStatus(db)
	if err != nil {
		t.Fatal(err)
	}
	if status.Ready || status.Current != 0 || status.Expected == 0 {
		t.Fatalf("status = %+v, want not ready with expected>0", status)
	}
}
