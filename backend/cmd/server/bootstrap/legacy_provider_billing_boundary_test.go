package bootstrap

import (
	"context"
	"testing"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

func TestWithProviderAnalyticsUsesTaskBillingCoordinator(t *testing.T) {
	billing := newTaskBillingCoordinator(&taskBillingRepositoryStub{})
	service := &Host{taskBillingCoordinator: billing}
	task := model.Task{ID: "task-1", UserID: "user-1"}

	ctx := withProviderAnalytics(context.Background(), service, task)
	metadata, effects, ok := generation.ExecutionFromContext(ctx)
	if !ok {
		t.Fatal("withProviderAnalytics() did not attach provider metadata")
	}
	if service.TaskBillingRuntime() != billing || metadata.Task == nil || metadata.TaskID != task.ID || effects.Lifecycle == nil {
		t.Fatal("execution must preserve task facts and the injected billing owner")
	}
}
