package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"yingce/backend/cmd/server/bootstrap"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/database"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

func TestSystemStatusTracksActiveTaskThroughDrain(t *testing.T) {
	var process platform.Process
	status := newSystemStatus(nil, &process, process.Error)
	worker := process.Worker()
	worker.Start()
	release := make(chan struct{})
	defer worker.Stop(context.Background())
	defer close(release)
	if !worker.GoTask(func() { <-release }) {
		t.Fatal("worker rejected initial task")
	}
	status.beginDrain()
	if snapshot := status.snapshot(context.Background()); !snapshot.Draining || snapshot.ActiveWorkerTasks != 1 || !worker.IsDraining() {
		t.Fatalf("active task missing during drain: %+v", snapshot)
	}
	if worker.GoTask(func() {}) {
		t.Fatal("draining worker accepted a new task")
	}
}

func TestSystemReadinessTracksStartupAndDrain(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: "file:system-status?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	svc := bootstrap.New(repository.New(db), t.TempDir())
	status := newSystemStatus(db, &svc.Process, svc.ValidateRuntime)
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
	svc := bootstrap.New(repository.New(db), t.TempDir())
	status := newSystemStatus(db, &svc.Process, svc.ValidateRuntime)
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
