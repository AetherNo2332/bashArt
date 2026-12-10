package bootstrap

import (
	"yingce/backend/internal/canvas/agentadapter/mediaflow"

	"yingce/backend/internal/model"
)

// prepareCloudAgentInternalMediaForTest mirrors the removed production adapter:
// resolve the run snapshot, admit the media args, prepare through the bound
// runtime, and project the legacy task request. Only tests need this path.
func prepareCloudAgentInternalMediaForTest(s *Host, run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, args cloudAgentMediaArgs) (CreateTaskRequest, error) {
	if s == nil || s.AgentMedia == nil {
		return CreateTaskRequest{}, mediaflow.ErrUnavailable
	}
	snapshot, err := cloudAgentMediaOperationSnapshot(run, state)
	if err != nil {
		return CreateTaskRequest{}, err
	}
	input, err := cloudAgentMediaDomainArgs(args)
	if err != nil {
		return CreateTaskRequest{}, err
	}
	request, plan, err := s.AgentMedia.PrepareInternal(snapshot, call, input)
	if err != nil {
		return CreateTaskRequest{}, err
	}
	req, _, err := s.cloudAgentMediaLegacyPreparation(request, plan)
	return req, err
}
