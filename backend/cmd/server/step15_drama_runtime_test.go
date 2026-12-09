package main

import (
	"errors"
	"testing"
	cp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/drama"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/skills"
)

func TestStep15DramaRuntimeRejectsMissingProjectRuntime(t *testing.T) {
	svc := &service.Service{}
	svc.ModelRuntime = &logicalmodel.Runtime{}
	runtime, err := newStep15DramaRuntime(step15DramaOptions{
		Service: svc, Repository: &repository.Repository{}, Coordinator: &platform.Coordinator{},
		Generation: &cp.GenerationRuntime{}, Skills: &skills.Service{},
	})
	if runtime != nil || !errors.Is(err, drama.ErrRuntimeUnavailable) {
		t.Fatalf("constructor without ProjectRuntime = %v, %v", runtime, err)
	}
}
