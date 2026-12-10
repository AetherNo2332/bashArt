package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/model"
	textprovider "yingce/backend/internal/provider/text"
	ecommerceadapter "yingce/backend/internal/taskadapters/ecommerce"
)

var (
	ErrEcommerceMaterializerUnavailable = errors.New("ecommerce task runtime: materializer dependencies are unavailable")
	ErrEcommerceMaterializerTask        = errors.New("ecommerce task runtime: task is not a materializable ecommerce result")
	ErrEcommerceMaterializerResult      = errors.New("ecommerce task runtime: result is not a valid ecommerce result")
)

func (s *Runtime) EcommerceTaskMaterializer() ecommerceadapter.Materializer {
	return ecommerceTaskMaterializer{runtime: s}
}

// ecommerceTaskMaterializer writes an already validated ecommerce task result
// into its project. The sink proved the lease/binding tuple; this type proves
// the target domain again (binding, task status, consumer and project owner)
// before persisting, and is idempotent by task result.
type ecommerceTaskMaterializer struct {
	runtime *Runtime
}

func (m ecommerceTaskMaterializer) Materialize(ctx context.Context, taskID string) error {
	if m.runtime == nil || dependencyMissing(m.runtime.store) || ctx == nil {
		return ErrEcommerceMaterializerUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return ErrEcommerceMaterializerTask
	}
	binding, err := m.runtime.store.TaskControlBindingForTask(taskID)
	if err != nil || binding == nil {
		return fmt.Errorf("%w: control binding is missing", ErrEcommerceMaterializerTask)
	}
	if binding.ConsumerKind != string(ecommerceadapter.ConsumerEcommerce) ||
		binding.TargetKind != string(ecommerceadapter.KindEcommerceProject) || strings.TrimSpace(binding.TargetID) == "" {
		return fmt.Errorf("%w: control binding is not an ecommerce project", ErrEcommerceMaterializerTask)
	}
	task, err := m.runtime.store.TaskForControlOwner(binding.OwnerKind, binding.OwnerID, taskID)
	if err != nil || task == nil {
		return fmt.Errorf("%w: task is missing for its binding owner", ErrEcommerceMaterializerTask)
	}
	if task.Status != model.TaskStatusSucceeded || task.ConsumerKind != string(ecommerceadapter.ConsumerEcommerce) ||
		task.TargetID != binding.TargetID {
		return fmt.Errorf("%w: task is not a succeeded ecommerce result", ErrEcommerceMaterializerTask)
	}
	var input struct {
		Metadata map[string]json.RawMessage `json:"metadata"`
	}
	_ = json.Unmarshal([]byte(task.InputJSON), &input)
	var stage string
	_ = json.Unmarshal(input.Metadata["stage"], &stage)
	switch stage {
	case "planning":
		return m.materializePlan(binding.OwnerID, binding.TargetID, task.ResultJSON)
	case "creative-directions":
		return m.verifyDirections(binding.OwnerID, task.ResultJSON)
	default:
		return fmt.Errorf("%w: unknown ecommerce stage %q", ErrEcommerceMaterializerTask, stage)
	}
}

// materializePlan stores the validated plan on the project with a compare-and-
// swap revision so a concurrent editor is never overwritten. Replaying the same
// task result is a no-op.
func (m ecommerceTaskMaterializer) materializePlan(ownerID, projectID, resultJSON string) error {
	var plan model.EcommercePlan
	if err := ecommerceagent.ParseJSON(textprovider.TaskResultText(resultJSON), &plan); err != nil || len(plan.Images) == 0 {
		return fmt.Errorf("%w: plan is empty or unparsable", ErrEcommerceMaterializerResult)
	}
	project, err := m.runtime.store.EcommerceProject(ownerID, projectID)
	if err != nil || project == nil || project.UserID != ownerID {
		return fmt.Errorf("%w: project is missing or not owned", ErrEcommerceMaterializerTask)
	}
	planJSON := textprovider.TaskResultText(resultJSON)
	var stored model.EcommercePlan
	if json.Unmarshal([]byte(project.PlanJSON), &stored) == nil && sameEcommercePlan(stored, plan) {
		return nil
	}
	project.PlanJSON = planJSON
	project.Status = "awaiting_confirmation"
	if err := m.runtime.store.SaveEcommerceProject(project, project.Revision); err != nil {
		return fmt.Errorf("%w: %v", ErrEcommerceMaterializerTask, err)
	}
	return nil
}

// verifyDirections is idempotent: direction results are stored while the text
// task runs, so the materializer only proves the stored recommendation exists.
func (m ecommerceTaskMaterializer) verifyDirections(ownerID, resultJSON string) error {
	var response ecommerceagent.DirectionsResponse
	if err := ecommerceagent.ParseJSON(textprovider.TaskResultText(resultJSON), &response); err != nil || strings.TrimSpace(response.RecommendationID) == "" {
		return fmt.Errorf("%w: directions are unparsable", ErrEcommerceMaterializerResult)
	}
	item, err := m.runtime.store.EcommerceRecommendation(ownerID, response.RecommendationID)
	if err != nil || item == nil || item.UserID != ownerID {
		return fmt.Errorf("%w: stored recommendation is missing or not owned", ErrEcommerceMaterializerTask)
	}
	return nil
}

func sameEcommercePlan(a, b model.EcommercePlan) bool {
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	if err != nil {
		return false
	}
	return string(left) == string(right)
}

var _ ecommerceadapter.Materializer = ecommerceTaskMaterializer{}
