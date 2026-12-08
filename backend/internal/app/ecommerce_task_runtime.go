package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/authz"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	ecommerceadapter "yingce/backend/internal/taskadapters/ecommerce"
)

// The adapter owns the authorizer/sink registration; the app only caches the
// construction result and maps principals. A missing repository is cached and
// returned on every call so ecommerce authorization can never run half-wired.
var (
	ErrEcommerceMaterializerUnavailable = errors.New("ecommerce task runtime: materializer dependencies are unavailable")
	ErrEcommerceMaterializerTask        = errors.New("ecommerce task runtime: task is not a materializable ecommerce result")
	ErrEcommerceMaterializerResult      = errors.New("ecommerce task runtime: result is not a valid ecommerce result")
)

// EcommerceTaskTargetRegistry builds the target authorizer registry that the
// task control plane uses for ecommerce submissions.
func (s *Service) EcommerceTaskTargetRegistry() (*authz.Registry, error) {
	if s.ecommerceTargetRegistry != nil {
		return s.ecommerceTargetRegistry, nil
	}
	if s.ecommerceTargetErr != nil {
		return nil, s.ecommerceTargetErr
	}
	if s.repo == nil {
		s.ecommerceTargetErr = ecommerceadapter.ErrUnavailable
		return nil, s.ecommerceTargetErr
	}
	registry, err := ecommerceadapter.BuildTargetRegistry(s.repo, nil, 0)
	if err != nil {
		s.ecommerceTargetErr = err
		return nil, err
	}
	s.ecommerceTargetRegistry = registry
	return registry, nil
}

// EcommerceTaskResultSink registers the ecommerce result sink for the task
// control plane. The sink revalidates the execution lease before delegating;
// the router only routes by consumer kind.
func (s *Service) EcommerceTaskResultSink() (*ecommerceadapter.ResultSink, error) {
	if s.ecommerceResultSink != nil {
		return s.ecommerceResultSink, nil
	}
	if s.ecommerceResultSinkErr != nil {
		return nil, s.ecommerceResultSinkErr
	}
	if s.repo == nil {
		s.ecommerceResultSinkErr = ecommerceadapter.ErrUnavailable
		return nil, s.ecommerceResultSinkErr
	}
	sink, router, err := ecommerceadapter.BuildResultSink(s.repo, ecommerceTaskMaterializer{service: s}, nil)
	if err != nil {
		s.ecommerceResultSinkErr = err
		return nil, err
	}
	s.ecommerceResultRouter = router
	s.ecommerceResultSink = sink
	return sink, nil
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
