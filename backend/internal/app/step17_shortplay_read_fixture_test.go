package app

import (
	"encoding/json"
	"errors"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
	shortplaypersist "yingce/backend/internal/shortplay/persistence"
)

func shortplayServiceForRepo(repo *repository.Repository) (*shortplay.Service, error) {
	if repo == nil {
		return nil, errors.New("shortplay: store is unavailable")
	}
	return shortplay.NewService(shortplay.ServiceOptions{Store: shortplaypersist.Store{Repository: repo}})
}
func shortplayAgentDomain(s *Service, repo *repository.Repository, domains ...*shortplay.Service) (*shortplay.Service, error) {
	if repo == nil || len(domains) == 0 || domains[0] == nil {
		return nil, errors.New("shortplay: execution domain is not configured")
	}
	cmds, err := s.cloudAgentCanvasCommandService(repo)
	if err != nil {
		return nil, err
	}
	return domains[0].WithStore(shortplaypersist.Store{Repository: repo}, shortplaypersist.Canvas{Commands: cmds, Repository: repo})
}
func shortplayAgentError(err error) error {
	if err == nil {
		return nil
	}
	var validation *shortplay.ValidationError
	if errors.As(err, &validation) {
		return canvasruntime.NewArgumentError(kernel.BadAuthRequest(validation.Message))
	}
	return shortplay.HTTPError(err)
}
func applyCloudAgentShortplayAsset(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, _ platform.RuntimePolicySetting, domains ...*shortplay.Service) (any, error) {
	return (*Service)(nil).applyCloudAgentShortplayAsset(repo, userID, canvasID, call, platform.RuntimePolicySetting{}, domains...)
}

type cloudAgentShortplayAssetPlan struct{ Preview cloudAgentApprovalPreview }

func prepareCloudAgentShortplayAsset(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (*cloudAgentShortplayAssetPlan, error) {
	svc, err := shortplayServiceForRepo(repo)
	if err != nil {
		return nil, err
	}
	plan, err := svc.PrepareAgentAsset(userID, canvasID, call.Function.Arguments)
	if err != nil {
		return nil, shortplayAgentError(err)
	}
	raw, err := json.Marshal(plan.Preview)
	if err != nil {
		return nil, err
	}
	var preview cloudAgentApprovalPreview
	if err = json.Unmarshal(raw, &preview); err != nil {
		return nil, err
	}
	return &cloudAgentShortplayAssetPlan{Preview: preview}, nil
}
