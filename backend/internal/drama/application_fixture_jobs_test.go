package drama

import (
	"context"
	"fmt"
	"io"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/timeline"
)

type fixtureJobs struct {
	repo        *repository.Repository
	fake        *fakeDramaBackend
	runtime     *Runtime
	project     *projectapp.Runtime
	failures    map[string]error
	extractTail func(string, string) (string, error)
}

var _ PlatformTaskPort = (*fixtureJobs)(nil)
var _ JobTaskPort = (*fixtureJobs)(nil)
var _ CanvasMediaPort = (*fixtureJobs)(nil)
var _ MediaPort = (*fixtureJobs)(nil)

func (s *fixtureJobs) StartTail(id string, work func() error) bool {
	s.failures[id] = work()
	return true
}
func (s *fixtureJobs) TakeTailFailure(id string) error {
	err := s.failures[id]
	delete(s.failures, id)
	return err
}
func (s *fixtureJobs) OpenResource(string, string) (*model.Resource, io.ReadCloser, error) {
	return nil, nil, fmt.Errorf("fixture has no resource file stream")
}
func (s *fixtureJobs) ExtractTail(user, id string) (string, error) {
	if s.extractTail != nil {
		return s.extractTail(user, id)
	}
	return s.fake.resource(user, "image", "image/png"), nil
}
func (s *fixtureJobs) InspectVideo(user string, row *model.Resource) (VideoFacts, error) {
	if row == nil || row.UserID != user {
		return VideoFacts{}, fmt.Errorf("fixture video owner mismatch")
	}
	return VideoFacts{DurationMs: row.DurationMs}, nil
}
func (s *fixtureJobs) RepairResourceDimensions(context.Context, *model.Resource) {}
func (s *fixtureJobs) RepairAssetDocument(row *model.Asset, repair assets.AssetDocumentRepair) (bool, error) {
	now := time.Now()
	raw, changed, err := assets.RepairAssetDocumentPayload([]byte(row.PayloadJSON), repair, now)
	if err != nil || !changed {
		return false, err
	}
	replaced, err := s.repo.ReplaceAssetPayloadIfUnchanged(row, string(raw), now)
	if err != nil || !replaced {
		return false, err
	}
	row.PayloadJSON, row.UpdatedAt = string(raw), now
	return true, nil
}
func (s *fixtureJobs) LinkAssetToProject(row *model.Asset, project string, now time.Time) error {
	position, err := s.repo.NextProjectAssetPosition(project, "")
	if err != nil {
		return err
	}
	_, err = s.repo.LinkProjectAsset(row, nil, &model.ProjectAssetLink{ID: newID(), ProjectID: project, AssetID: row.ID, Position: position, CreatedAt: now})
	return err
}
func (s *fixtureJobs) ResolveVoiceProfile(user, profile, resource, name string) (*model.VoiceProfile, error) {
	return s.projectRuntime().ResolveVoiceProfile(user, profile, resource, name)
}
func (*fixtureJobs) ActiveTaskLimit() (int, error) { return 64, nil }

func (s *fixtureJobs) CommitJobTask(job *model.DramaJob, row *model.Task, order *model.BillingOrder, submissions ...*model.PlatformSubmission) (*model.Task, error) {
	if job == nil || row == nil || job.ProjectID != row.ProjectID {
		return nil, ErrTaskControlUnavailable
	}
	project, err := s.repo.ProjectForUser(row.UserID, job.ProjectID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	owner := identity.OwnerScope{Kind: identity.OwnerUser, ID: project.UserID}
	grant := identity.Grant{ID: newID(), Subject: "user:" + row.UserID, Owner: owner, Target: identity.ResourceRef{Kind: KindProject, ID: project.ID}, Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite), Epoch: 1, ExpiresAt: now.Add(time.Hour)}
	binding, err := NewControlBinding(row, owner, grant, now)
	if err != nil {
		return nil, err
	}
	row.OwnerKind, row.TargetKind, row.TargetID = string(owner.Kind), string(KindProject), project.ID
	row.ConsumerKind, row.GrantID, row.ControlEpoch = string(Consumer), grant.ID, grant.Epoch
	bound := *job
	bound.Status, bound.TaskID, bound.CostMicrocredits = model.DramaJobRunning, row.ID, 0
	if bound.StartedAt == nil {
		bound.StartedAt = &now
	}
	hook := func(tx *repository.Repository, _ *model.Task) error { return tx.CreateTaskControlBinding(binding) }
	err = s.repo.Transaction(func(tx *repository.Repository) error {
		if order != nil {
			row.BillingOrderID = order.ID
			if err := tx.CreateTaskWithCreditReservationAndHook(row, order, 64, hook, submissions...); err != nil {
				return err
			}
		} else if err := tx.CreateTaskWithActiveLimitAndHook(row, 64, hook, submissions...); err != nil {
			return err
		}
		return tx.BindDramaJobTask(&bound, job.Status, job.TaskID)
	})
	if err != nil {
		return nil, err
	}
	*job = bound
	return row, nil
}
func (s *fixtureJobs) SubmitPlatformTask(user string, job *model.DramaJob, request TaskRequest) (*model.Task, bool, error) {
	var input map[string]any
	if err := decodeJSON(request.Input, &input); err != nil {
		return nil, false, err
	}
	req := CreateTaskRequest{ProjectID: request.ProjectID, Type: request.Type, Operation: request.Operation, Prompt: request.Prompt, LogicalModelID: request.LogicalModelID, Model: request.Model, Input: input}
	row, err := s.fake.buildTask(user, req, nil)
	if err != nil {
		return nil, false, err
	}
	row, err = s.CommitJobTask(job, row, nil)
	return row, false, err
}
func (s *fixtureJobs) CreateRenderTask(project *model.Project, plan timeline.RenderProject, job *model.DramaJob) (*model.Task, bool, error) {
	req := CreateTaskRequest{ProjectID: project.ID, Type: model.TaskTypeTimelineRender, Input: map[string]any{}}
	row, err := s.fake.buildTask(project.UserID, req, &plan)
	if err != nil {
		return nil, false, err
	}
	row.InputJSON = "{}"
	row, err = s.CommitJobTask(job, row, nil)
	return row, false, err
}
