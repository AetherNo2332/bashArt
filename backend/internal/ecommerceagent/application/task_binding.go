package application

import (
	"context"
	"encoding/json"
	"strings"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	ecommerceadapter "yingce/backend/internal/taskadapters/ecommerce"
)

func (s *Runtime) EcommerceTaskPrincipal(userID string) (identity.Principal, error) {
	if s == nil || dependencyMissing(s.store) || s.deps.TaskPrincipal == nil {
		return identity.Principal{}, ecommerceadapter.ErrUnavailable
	}
	return s.deps.TaskPrincipal(userID)
}
func (s *Runtime) EcommerceTaskSubmissionControl(userID, projectID string) (BindingHook, error) {
	if s == nil || dependencyMissing(s.store) {
		return nil, ecommerceadapter.ErrUnavailable
	}
	if s.deps.GrantForTarget == nil {
		return nil, ErrTaskControlUnavailable
	}
	projectID = strings.TrimSpace(projectID)
	principal, err := s.EcommerceTaskPrincipal(userID)
	if err != nil {
		return nil, err
	}
	grant, err := s.deps.GrantForTarget(context.Background(), principal, ecommerceadapter.ProjectTarget(projectID))
	if err != nil {
		return nil, err
	}
	return func(tx BindingStore, row *model.Task) error {
		if dependencyMissing(tx) {
			return ecommerceadapter.ErrUnavailable
		}
		binding, err := ecommerceadapter.NewProjectBinding(ecommerceadapter.BindingRequest{Task: row, Principal: principal, Grant: grant, ProjectID: projectID, Now: s.deps.Now()})
		if err != nil {
			return err
		}
		applyTaskControlBinding(row, binding)
		if err := tx.SaveTask(row); err != nil {
			return err
		}
		return tx.CreateTaskControlBinding(binding)
	}, nil
}
func (s *Runtime) EcommercePlatformTaskHook(row *model.Task) (BindingHook, error) {
	if row == nil {
		return nil, nil
	}
	var input struct {
		Metadata map[string]json.RawMessage `json:"metadata"`
	}
	if json.Unmarshal([]byte(row.InputJSON), &input) != nil {
		return nil, nil
	}
	project, matched, err := submissionProject(input.Metadata, row.ProjectID)
	if err != nil || !matched {
		return nil, err
	}
	return s.EcommerceTaskSubmissionControl(row.UserID, project)
}
func (s *Runtime) EcommerceCreateTaskHook(userID, taskProjectID string, raw json.RawMessage) (BindingHook, error) {
	var input struct {
		Metadata map[string]json.RawMessage `json:"metadata"`
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return nil, err
	}
	project, matched, err := submissionProject(input.Metadata, taskProjectID)
	if err != nil || !matched {
		return nil, err
	}
	return s.EcommerceTaskSubmissionControl(userID, project)
}
func submissionProject(metadata map[string]json.RawMessage, taskProjectID string) (string, bool, error) {
	var source, stage, project string
	_ = json.Unmarshal(metadata["source"], &source)
	if source != "ecommerce-agent" {
		return "", false, nil
	}
	_ = json.Unmarshal(metadata["stage"], &stage)
	switch stage {
	case "planning", "creative-directions", "product-understanding":
	default:
		return "", false, nil
	}
	_ = json.Unmarshal(metadata["ecommerceProjectId"], &project)
	project = strings.TrimSpace(project)
	if project == "" {
		return "", true, ErrSubmissionTarget
	}
	if declared := strings.TrimSpace(taskProjectID); declared != "" && declared != project {
		return "", true, ErrSubmissionTarget
	}
	return project, true, nil
}
func applyTaskControlBinding(row *model.Task, binding *model.TaskControlBinding) {
	if row == nil || binding == nil {
		return
	}
	row.OwnerKind = binding.OwnerKind
	row.TargetKind = binding.TargetKind
	row.TargetID = binding.TargetID
	row.ConsumerKind = binding.ConsumerKind
	row.GrantID = binding.GrantID
	row.ControlEpoch = binding.Epoch
}
