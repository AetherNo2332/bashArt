package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/authz"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	ecommerceadapter "yingce/backend/internal/taskadapters/ecommerce"
)

// The adapter owns the authorizer/sink construction; app only maps principals
// and exposes the materializer and submission hook to the composition root.
var (
	ErrEcommerceMaterializerUnavailable = errors.New("ecommerce task runtime: materializer dependencies are unavailable")
	ErrEcommerceMaterializerTask        = errors.New("ecommerce task runtime: task is not a materializable ecommerce result")
	ErrEcommerceMaterializerResult      = errors.New("ecommerce task runtime: result is not a valid ecommerce result")
)

// EcommerceTaskMaterializer exposes the production ecommerce result writer so
// the composition root builds the sink through ecommerceadapter.BuildResultSink
// instead of caching an app-private sink and router.
func (s *Service) EcommerceTaskMaterializer() ecommerceadapter.Materializer {
	return ecommerceTaskMaterializer{service: s}
}

// errEcommerceTaskControlUnavailable fails an ecommerce submission closed when
// the composition root did not inject the task control plane. An ecommerce
// submission always declares its project target, so falling back to a
// binding-free task would silently disable result delivery.
var errEcommerceTaskControlUnavailable = errors.New("ecommerce task control: grantor is not configured")

// errEcommerceSubmissionTarget fails an ecommerce submission closed when the
// normalized input does not name the project the task row is attributed to.
var errEcommerceSubmissionTarget = errors.New("ecommerce task control: submission project is missing or mismatched")

// EcommerceTaskSubmissionControl mints the control-plane grant for one
// ecommerce project submission and returns the hook that writes the durable
// binding inside the same transaction as the task row. Authority comes only
// from the server-side principal and the registered ecommerce authorizer.
func (s *Service) EcommerceTaskSubmissionControl(userID, projectID string) (repository.TaskCreateHook, error) {
	if s == nil || s.repo == nil {
		return nil, ecommerceadapter.ErrUnavailable
	}
	if s.taskControl == nil {
		return nil, errEcommerceTaskControlUnavailable
	}
	projectID = strings.TrimSpace(projectID)
	principal, err := s.EcommerceTaskPrincipal(userID)
	if err != nil {
		return nil, err
	}
	grant, err := s.taskControl.GrantForTarget(context.Background(), principal, ecommerceadapter.ProjectTarget(projectID))
	if err != nil {
		return nil, err
	}
	return func(repo *repository.Repository, task *model.Task) error {
		binding, bindingErr := ecommerceadapter.NewProjectBinding(ecommerceadapter.BindingRequest{
			Task: task, Principal: principal, Grant: grant, ProjectID: projectID, Now: time.Now(),
		})
		if bindingErr != nil {
			return bindingErr
		}
		// The task row was created before this hook runs; stamp the same
		// authority tuple the binding carries so control-plane claim and lease
		// fencing can read it. Binding-only writes fail TaskForExecution.
		applyTaskControlBinding(task, binding)
		if err := repo.Save(task); err != nil {
			return err
		}
		return repo.CreateTaskControlBinding(binding)
	}, nil
}

// applyTaskControlBinding copies the durable binding's authority tuple onto the
// task row. Both rows are written in the same transaction.
func applyTaskControlBinding(task *model.Task, binding *model.TaskControlBinding) {
	if task == nil || binding == nil {
		return
	}
	task.OwnerKind = binding.OwnerKind
	task.TargetKind = binding.TargetKind
	task.TargetID = binding.TargetID
	task.ConsumerKind = binding.ConsumerKind
	task.GrantID = binding.GrantID
	task.ControlEpoch = binding.Epoch
}

// EcommercePlatformTaskHook returns the control-plane binding hook for a task
// committed through the shared creation platform. The normalized input names
// the ecommerce project explicitly; metadata only selects the branch, while
// the grant is still minted by the registered authorizer from the server-side
// principal. A declared ecommerce submission with a missing or mismatched
// project id fails closed instead of falling back to a binding-free task.
func (s *Service) EcommercePlatformTaskHook(task *model.Task) (repository.TaskCreateHook, error) {
	if task == nil {
		return nil, nil
	}
	projectID, ecommerce, err := ecommerceSubmissionProject(task)
	if err != nil || !ecommerce {
		return nil, err
	}
	return s.EcommerceTaskSubmissionControl(task.UserID, projectID)
}

// EcommerceCreateTaskHook returns the binding hook for a non-idempotent task
// creation. The normalized input is the same snapshot the task row will store,
// so detection and the eventual binding agree on the project.
func (s *Service) EcommerceCreateTaskHook(userID, taskProjectID string, input map[string]any) (repository.TaskCreateHook, error) {
	metadata, _ := input["metadata"].(map[string]any)
	projectID, ecommerce, err := ecommerceSubmissionProjectMetadata(metadata, taskProjectID)
	if err != nil || !ecommerce {
		return nil, err
	}
	return s.EcommerceTaskSubmissionControl(userID, projectID)
}

func ecommerceSubmissionProject(task *model.Task) (string, bool, error) {
	var input struct {
		Metadata map[string]any `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		return "", false, nil
	}
	return ecommerceSubmissionProjectMetadata(input.Metadata, task.ProjectID)
}

func ecommerceSubmissionProjectMetadata(metadata map[string]any, taskProjectID string) (string, bool, error) {
	if metadata == nil || stringValue(metadata["source"]) != "ecommerce-agent" {
		return "", false, nil
	}
	switch stringValue(metadata["stage"]) {
	case "planning", "creative-directions", "product-understanding":
	default:
		return "", false, nil
	}
	projectID := strings.TrimSpace(stringValue(metadata["ecommerceProjectId"]))
	if projectID == "" {
		return "", true, errEcommerceSubmissionTarget
	}
	if declared := strings.TrimSpace(taskProjectID); declared != "" && declared != projectID {
		return "", true, errEcommerceSubmissionTarget
	}
	return projectID, true, nil
}

// ecommerceTaskMaterializer writes an already validated ecommerce task result
// into its project. The sink proved the lease/binding tuple; this type proves
// the target domain again (binding, task status, consumer and project owner)
// before persisting, and is idempotent by task result.
type ecommerceTaskMaterializer struct {
	service *Service
}

func (m ecommerceTaskMaterializer) Materialize(ctx context.Context, taskID string) error {
	if m.service == nil || m.service.repo == nil || ctx == nil {
		return ErrEcommerceMaterializerUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return ErrEcommerceMaterializerTask
	}
	binding, err := m.service.repo.TaskControlBindingForTask(taskID)
	if err != nil || binding == nil {
		return fmt.Errorf("%w: control binding is missing", ErrEcommerceMaterializerTask)
	}
	if binding.ConsumerKind != string(ecommerceadapter.ConsumerEcommerce) ||
		binding.TargetKind != string(ecommerceadapter.KindEcommerceProject) || strings.TrimSpace(binding.TargetID) == "" {
		return fmt.Errorf("%w: control binding is not an ecommerce project", ErrEcommerceMaterializerTask)
	}
	task, err := m.service.repo.TaskForControlOwner(binding.OwnerKind, binding.OwnerID, taskID)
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
	if err := ecommerceagent.ParseJSON(taskResultText(resultJSON), &plan); err != nil || len(plan.Images) == 0 {
		return fmt.Errorf("%w: plan is empty or unparsable", ErrEcommerceMaterializerResult)
	}
	project, err := m.service.repo.EcommerceProject(ownerID, projectID)
	if err != nil || project == nil || project.UserID != ownerID {
		return fmt.Errorf("%w: project is missing or not owned", ErrEcommerceMaterializerTask)
	}
	planJSON := taskResultText(resultJSON)
	var stored model.EcommercePlan
	if json.Unmarshal([]byte(project.PlanJSON), &stored) == nil && sameEcommercePlan(stored, plan) {
		return nil
	}
	project.PlanJSON = planJSON
	project.Status = "awaiting_confirmation"
	if err := m.service.repo.SaveEcommerceProject(project, project.Revision); err != nil {
		return fmt.Errorf("%w: %v", ErrEcommerceMaterializerTask, err)
	}
	return nil
}

// verifyDirections is idempotent: direction results are stored while the text
// task runs, so the materializer only proves the stored recommendation exists.
func (m ecommerceTaskMaterializer) verifyDirections(ownerID, resultJSON string) error {
	var response ecommerceagent.DirectionsResponse
	if err := ecommerceagent.ParseJSON(taskResultText(resultJSON), &response); err != nil || strings.TrimSpace(response.RecommendationID) == "" {
		return fmt.Errorf("%w: directions are unparsable", ErrEcommerceMaterializerResult)
	}
	item, err := m.service.repo.EcommerceRecommendation(ownerID, response.RecommendationID)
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

// EcommerceTaskPrincipal mints the principal used to authorize an ecommerce
// target. It delegates to the single app-level TaskPrincipal so ecommerce and
// canvas cannot drift into two identity mappings, and it keeps the ecommerce
// adapter's error contract for an unavailable repository or unknown account.
func (s *Service) EcommerceTaskPrincipal(userID string) (identity.Principal, error) {
	principal, err := s.TaskPrincipal(userID)
	switch {
	case errors.Is(err, errTaskPrincipalUnavailable):
		return identity.Principal{}, ecommerceadapter.ErrUnavailable
	case errors.Is(err, errTaskPrincipalAccount):
		return identity.Principal{}, ecommerceadapter.ErrPrincipalRequired
	case errors.Is(err, modelaccess.ErrUnsupportedRole):
		return identity.Principal{}, authz.ErrInvalidUserFacts
	default:
		return principal, err
	}
}
