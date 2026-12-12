package bootstrap

import (
	"context"
	"encoding/json"
	"strings"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
)

// These helpers only serve legacy media tests. Production media queries and
// batch control execute through the mediaflow runtime and its typed port.

const (
	cloudAgentModelQueryDefaultLimit = 20
)

type cloudAgentModelIntentArgs = mediaflow.IntentArgs

func cloudAgentModelIntentSpecs(a cloudAgentModelIntentArgs) map[string]any {
	return mediaDecode[map[string]any](mediaflow.IntentSpecs(mediaflow.IntentArgs(a)))
}

func (s *Host) cloudAgentModelIntent(userID, canvasID, arguments string) (*logicalmodel.Intent, error) {
	intent, _, err := s.cloudAgentModelIntentWithSpecs(userID, canvasID, arguments)
	return intent, err
}

func (s *Host) cloudAgentModelIntentWithSpecs(userID, canvasID, arguments string) (*logicalmodel.Intent, cloudAgentModelIntentArgs, error) {
	if s == nil || s.AgentMedia == nil {
		return nil, cloudAgentModelIntentArgs{}, mediaflow.ErrUnavailable
	}
	raw, args, err := s.AgentMedia.ModelIntent(userID, canvasID, arguments)
	if err != nil || len(raw) == 0 {
		return nil, cloudAgentModelIntentArgs(args), err
	}
	var intent logicalmodel.Intent
	err = json.Unmarshal(raw, &intent)
	return &intent, cloudAgentModelIntentArgs(args), err
}

func (s *Host) cloudAgentModelIntentFromDocumentWithArgs(userID, projectID, arguments string, a cloudAgentModelIntentArgs, doc map[string]any) (*logicalmodel.Intent, error) {
	if s == nil || s.AgentMedia == nil {
		return nil, mediaflow.ErrUnavailable
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	raw, err = s.AgentMedia.ModelIntentDocument(userID, projectID, arguments, mediaflow.IntentArgs(a), raw)
	if err != nil {
		return nil, err
	}
	var intent logicalmodel.Intent
	err = json.Unmarshal(raw, &intent)
	return &intent, err
}

type cloudAgentModelView string

const (
	cloudAgentModelViewCandidates cloudAgentModelView = "candidates"
	cloudAgentModelViewExcluded   cloudAgentModelView = "excluded"
	cloudAgentModelViewDetails    cloudAgentModelView = "details"
)

type cloudAgentModelQueryOptions struct {
	View      cloudAgentModelView
	Offset    int
	Limit     int
	DetailIDs []string
}

func parseCloudAgentModelQueryOptions(view string, offset, limit int, detailIDs []string) (cloudAgentModelQueryOptions, error) {
	next, err := mediaflow.ParseQueryOptions(view, offset, limit, detailIDs)
	return cloudAgentModelQueryOptions{View: cloudAgentModelView(next.View), Offset: next.Offset, Limit: next.Limit, DetailIDs: next.DetailIDs}, err
}

func (s *Host) cloudAgentModelQuery(userID string, intent logicalmodel.Intent, requested map[string]any, options cloudAgentModelQueryOptions) (*cloudAgentModelQueryResult, error) {
	return s.cloudAgentModelQueryWithKnown(userID, intent, requested, nil, options)
}

func (s *Host) cloudAgentModelQueryWithKnown(userID string, intent logicalmodel.Intent, requested, known map[string]any, options cloudAgentModelQueryOptions) (*cloudAgentModelQueryResult, error) {
	if s == nil || s.AgentMedia == nil {
		return nil, mediaflow.ErrUnavailable
	}
	intentRaw, err := json.Marshal(intent)
	if err != nil {
		return nil, err
	}
	requestedRaw, err := json.Marshal(requested)
	if err != nil {
		return nil, err
	}
	knownRaw, err := json.Marshal(known)
	if err != nil {
		return nil, err
	}
	raw, err := s.AgentMedia.QueryModels(userID, intentRaw, requestedRaw, knownRaw, mediaflow.QueryOptions{View: string(options.View), Offset: options.Offset, Limit: options.Limit, DetailIDs: options.DetailIDs})
	if err != nil {
		return nil, err
	}
	var result cloudAgentModelQueryResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func cloudAgentGroupQuote(catalog *cloudAgentModelQueryResult, rowCount int) map[string]any {
	raw, err := json.Marshal(catalog)
	if err != nil {
		return nil
	}
	return cloudAgentLegacyGroupQuoteResult(mediaflow.GroupQuote(raw, rowCount))
}

var cloudAgentModelSelectionDescription = cloudAgentToolText("model_selection")

var cloudAgentModelSelectionProvided = logicalmodel.SelectionProvided

const (
	cloudAgentMediaBatchPhaseCanary     = "canary"
	cloudAgentMediaBatchPhaseCanaryDone = "canary_done"
	cloudAgentMediaBatchItemPending     = "pending"
	cloudAgentMediaBatchItemSubmitted   = "submitted"
	cloudAgentMediaBatchItemFailed      = "failed"
)

func cloudAgentMediaBatchActive(state *cloudAgentRuntime) bool {
	return state != nil && state.MediaBatch.Active()
}

type cloudAgentMediaBatchArgs = canvasruntime.RunBatchArgs

func (s *Host) decodeCloudAgentBatchSelection(userID, raw string) (cloudAgentMediaBatchArgs, error) {
	args, err := mediaflow.DecodeBatchArgs(raw)
	args.ChannelModelID = ""
	if err != nil || !cloudAgentModelSelectionProvided(raw) {
		return args, err
	}
	input := cloudAgentMediaArgs{SelectionID: args.SelectionID, LogicalModelID: args.LogicalModelID, ChannelID: args.ChannelID, ChannelModelKey: args.ChannelModelKey}
	if err := s.validateCloudAgentModelSelection(userID, raw, &input); err != nil {
		return args, err
	}
	args.ChannelModelID, args.LogicalModelID, args.ChannelID, args.ChannelModelKey = input.ChannelModelID, input.LogicalModelID, input.ChannelID, input.ChannelModelKey
	return args, nil
}

func cloudAgentMediaBatchItemArgs(doc map[string]any, args cloudAgentMediaBatchArgs, index int) (cloudAgentMediaArgs, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return cloudAgentMediaArgs{}, err
	}
	next, err := mediaflow.BatchItemArgs(raw, args, index)
	if err != nil {
		return cloudAgentMediaArgs{}, err
	}
	var result cloudAgentMediaArgs
	err = cloudAgentMediaAdoptDomainArgs(&result, next)
	return result, err
}

func cloudAgentMediaBatchCallArguments(args cloudAgentMediaBatchArgs) ([]byte, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	return mediaflow.StripInternalSelection(raw)
}

func (s *Host) applyCloudAgentProjectDefaultModel(run *model.CloudAgentExecution, state *cloudAgentRuntime, raw string, a *cloudAgentMediaArgs) (bool, error) {
	if s == nil || run == nil || state == nil || a == nil {
		return false, mediaflow.ErrUnavailable
	}
	if cloudAgentModelSelectionProvided(raw) {
		return false, nil
	}
	if s.AgentMedia == nil {
		return false, mediaflow.ErrUnavailable
	}
	args, err := cloudAgentMediaDomainArgs(*a)
	if err != nil {
		return false, err
	}
	args.Mode = strings.ToLower(strings.TrimSpace(args.Mode))
	next, used, err := s.AgentMedia.ProjectDefault(mediaflow.Run{Identity: mediaflow.Identity{UserID: run.UserID, RunID: run.ID}, CanvasID: state.Request.CanvasID}, raw, args)
	if err != nil {
		return false, err
	}
	return used, cloudAgentMediaAdoptDomainArgs(a, next)
}

func (s *Host) validateCloudAgentModelSelection(userID, raw string, a *cloudAgentMediaArgs, flags ...bool) error {
	if a == nil {
		return mediaflow.ErrUnavailable
	}
	args, err := cloudAgentMediaDomainArgs(*a)
	if err != nil {
		return err
	}
	var runtime *mediaflow.Runtime
	if s != nil {
		runtime = s.AgentMedia
	}
	next, err := runtime.ValidateSelection(userID, raw, args, len(flags) > 0 && flags[0])
	if err != nil {
		return err
	}
	return cloudAgentMediaAdoptDomainArgs(a, next)
}

func (s *Host) bindCloudAgentInternalSelection(userID string, args *cloudAgentMediaArgs) error {
	if s == nil || s.AgentMedia == nil || args == nil {
		return mediaflow.ErrUnavailable
	}
	input, err := cloudAgentMediaDomainArgs(*args)
	if err != nil {
		return err
	}
	next, err := s.AgentMedia.BindSelection(userID, input)
	if err != nil {
		return err
	}
	return cloudAgentMediaAdoptDomainArgs(args, next)
}

func (s *Host) stepCloudAgentMediaBatch(ctx context.Context, userID, runID string) (bool, error) {
	if s == nil || s.AgentMedia == nil {
		return false, mediaflow.ErrUnavailable
	}
	return s.AgentMedia.StepBatch(ctx, userID, runID)
}

func (s *Host) materializeCloudAgentStoryboardTask(task *model.Task) error {
	if s == nil || s.AgentStoryboardTasks == nil {
		return mediaflow.ErrUnavailable
	}
	return (&step17MediaStoryboard{repo: s.repo, svc: s}).Materialize(task)
}

func (s *Host) signCloudAgentSelection(payload string) (string, error) {
	key, err := s.SettingsEncryptionKey()
	if err != nil {
		return "", err
	}
	return logicalmodel.SignSelectionPayload(payload, key), nil
}

func cloudAgentCapabilityGuide() string { return canvasruntime.CapabilityGuide() }

func validateCloudAgentMediaArgs(a cloudAgentMediaArgs, state *cloudAgentRuntime) error {
	if state == nil {
		return mediaflow.ErrUnavailable
	}
	args, err := cloudAgentMediaDomainArgs(a)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return mediaflow.ValidateArgs(args, raw)
}
func validateCloudAgentMediaReferences(mode string, refs map[string]any) error {
	raw, err := json.Marshal(refs)
	if err != nil {
		return err
	}
	return mediaflow.ValidateReferences(mode, raw)
}

func cloudAgentMediaTargetIssue(node map[string]any, nodeType string) (string, string) {
	return canvasruntime.MediaTargetIssue(mediaJSON(node), nodeType)
}
func cloudAgentMediaConnections(edges []map[string]any, a cloudAgentMediaArgs) []map[string]any {
	return mediaDecode[[]map[string]any](canvasruntime.MediaConnections(mediaJSON(edges), mediaDependencyArgs(a)), nil)
}

func lenAnySlice(value any) int {
	switch items := value.(type) {
	case []any:
		return len(items)
	case []map[string]any:
		return len(items)
	default:
		return 0
	}
}

type cloudAgentImageNodeProjection struct{ nodes []map[string]any }

func (h cloudAgentImageNodeProjection) NodeCount() int { return len(h.nodes) }
func (h cloudAgentImageNodeProjection) NodeKind(index int) string {
	return stringValue(h.nodes[index]["type"])
}
func cloudAgentInspectedImageNodeCount(doc map[string]any) int {
	return mediaflow.CountImageNodes(cloudAgentImageNodeProjection{nodes: creationMaps(doc["nodes"])})
}
