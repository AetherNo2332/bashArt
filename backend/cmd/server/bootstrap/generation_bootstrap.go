package bootstrap

import (
	resourceapi "yingce/backend/internal/assets/resource"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
	workflowapp "yingce/backend/internal/tools/workflow/application"
)

// composeGenerationExecution delegates to the single runtime constructor in
// generation_runtime.go. The caller publishes the returned values on Host.
func composeGenerationExecution(repo *repository.Repository, svc *Host, dataDir string) (*generationRuntime, *taskapp.MediaRuntime, *resourceapi.GeneratedFallback, *workflowapp.Runtime, error) {
	return newGenerationExecution(repo, svc, dataDir)
}
