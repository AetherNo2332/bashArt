package shortplay

import (
	"context"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

type adapterTestHost struct{ options []ModelOption }

func (h adapterTestHost) ShortplayModelOptions(string, string) ([]ModelOption, error) {
	return h.options, nil
}
func (adapterTestHost) RequireShortplayModel(string, string, ModelChoice) error { return nil }
func (adapterTestHost) ShortplayImageRequest(ModelChoice, string, string) ImageRequest {
	return ImageRequest{}
}
func (adapterTestHost) ShortplayWritingSkill(string, *SkillRef) (*production.WritingSkill, error) {
	return nil, nil
}

func TestRuntimeAdapterUsesExplicitOwners(t *testing.T) {
	ran, draining := false, false
	adapter := NewRuntimeAdapter(RuntimeOptions{
		Host: adapterTestHost{options: []ModelOption{{}}},
		Submit: func(string, string, TaskRequest, TaskCreatedEffect) (*model.Task, error) {
			return &model.Task{ID: "task-1"}, nil
		},
		RunLoop: func(func(context.Context)) {
			ran = true
		},
		Draining: func() bool { return draining },
	})
	options, err := adapter.ModelOptions("user", "image")
	if err != nil || len(options) != 1 {
		t.Fatalf("model options = %v, %v", options, err)
	}
	adapter.RunWorker(func(context.Context) {})
	if !ran {
		t.Fatal("run loop owner was not called")
	}
	if adapter.IsDraining() {
		t.Fatal("draining owner was not used")
	}
	draining = true
	if !adapter.IsDraining() {
		t.Fatal("draining owner change was not observed")
	}
	if !(NewRuntimeAdapter(RuntimeOptions{}).IsDraining()) {
		t.Fatal("worker-less adapter must report draining")
	}
}

func TestRuntimeAdapterSubmitRequiresEffectAndHost(t *testing.T) {
	adapter := NewRuntimeAdapter(RuntimeOptions{Host: adapterTestHost{}})
	if _, err := adapter.Submit("user", "shortplay", TaskRequest{}, nil); err == nil {
		t.Fatal("nil task creation effect accepted")
	}
	if _, err := adapter.Submit("user", "shortplay", TaskRequest{}, func(SubmissionTx, *model.Task) error { return nil }); err == nil {
		t.Fatal("missing submission host accepted")
	}
	task, err := adapterWithSubmit().Submit("user", "shortplay", TaskRequest{}, func(SubmissionTx, *model.Task) error { return nil })
	if err != nil || task == nil || task.ID != "task-1" {
		t.Fatalf("submitted task = %+v, %v", task, err)
	}
}

func adapterWithSubmit() RuntimeAdapter {
	return NewRuntimeAdapter(RuntimeOptions{
		Host: adapterTestHost{},
		Submit: func(string, string, TaskRequest, TaskCreatedEffect) (*model.Task, error) {
			return &model.Task{ID: "task-1"}, nil
		},
	})
}

func TestResultApplierRejectsMissingOwners(t *testing.T) {
	var applier ResultApplier
	if err := applier.ApplyTaskResult(context.Background(), "shortplay", "owner", "task"); err == nil {
		t.Fatal("missing service accepted")
	}
	applier.Service = &Service{}
	if err := applier.ApplyTaskResult(nil, "shortplay", "owner", "task"); err == nil {
		t.Fatal("missing context accepted")
	}
}
