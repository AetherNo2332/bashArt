package bootstrap

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	projectagent "yingce/backend/internal/project/agentadapter"
	"yingce/backend/internal/repository"
	tasks "yingce/backend/internal/task/canvasbinding"
)

func storyboardArguments(call cloudAgentCall) (map[string]any, string, error) {
	raw, action, err := runops.StoryboardArguments(call)
	if err != nil {
		return nil, action, err
	}
	var fields map[string]any
	err = json.Unmarshal(raw, &fields)
	return fields, action, err
}
func prepareStoryboardWriteCall(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, fields map[string]any, action string) (cloudAgentCall, error) {
	_, _, doc, err := repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return call, err
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return call, err
	}
	document, err := json.Marshal(doc)
	if err != nil {
		return call, err
	}
	return runops.PrepareStoryboardWrite(call, raw, document, action)
}
func cloudAgentStoryboardMarkdown(value map[string]any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	text, err := runops.StoryboardMarkdown(raw)
	if err != nil {
		panic(err)
	}
	return text
}
func (s *Host) cloudAgentResolveSplitModelSelection(run *model.CloudAgentExecution, state *cloudAgentRuntime, fields map[string]any) (string, string, string, bool, error) {
	if s == nil || run == nil || state == nil || s.AgentCanvasSplitModels == nil {
		return "", "", "", false, runops.ErrUnavailable
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return "", "", "", false, err
	}
	selected, err := runops.ResolveSplitSelection(s.AgentCanvasSplitModels(run.UserID), raw, state.Request.ChannelID, state.Request.ChannelModelKey)
	return selected.LogicalModelID, selected.ChannelID, selected.ModelKey, selected.Fallback, err
}
func resolveCloudAgentStoryboardGeneration(doc map[string]any, a cloudAgentMediaArgs) (cloudAgentMediaArgs, tasks.Consumer, error) {
	next, err := cloudAgentMediaDomainArgs(a)
	if err != nil {
		return a, tasks.Consumer{}, err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return a, tasks.Consumer{}, err
	}
	call := cloudAgentCall{}
	call.Function.Arguments = "{}"
	next, err = mediaflow.ResolveStoryboardArguments(raw, call, next)
	if err != nil {
		return a, tasks.Consumer{}, err
	}
	err = cloudAgentMediaAdoptDomainArgs(&a, next)
	return a, tasks.Consumer{Kind: "storyboard", RowID: a.StoryboardRowID, Field: a.Mode + "NodeId", OutputNodeID: a.NodeID}, err
}
func cloudAgentStoryboardOutputTarget(doc map[string]any, a cloudAgentMediaArgs, userID, seed string) (cloudAgentMediaArgs, error) {
	next, err := cloudAgentMediaDomainArgs(a)
	if err != nil {
		return a, err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return a, err
	}
	next, err = mediaflow.StoryboardOutputTarget(raw, next, userID, seed)
	if err != nil {
		return a, err
	}
	return a, cloudAgentMediaAdoptDomainArgs(&a, next)
}

type step17StoryboardFixtureHost struct{ canvasruntime.ReadProjection }

func (h step17StoryboardFixtureHost) SaveStoryboardDocument(tx *repository.Repository, row *model.CanvasProject, raw json.RawMessage) (json.RawMessage, error) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if err := saveCloudAgentDocument(tx, row, doc, platform.RuntimePolicySetting{}); err != nil {
		return nil, err
	}
	return json.Marshal(doc)
}
func (h step17StoryboardFixtureHost) StoryboardCharacterVersion(repo *repository.Repository, userID string, raw json.RawMessage) (json.RawMessage, error) {
	var node map[string]any
	if err := json.Unmarshal(raw, &node); err != nil {
		return nil, err
	}
	value, err := cloudAgentStoryboardFixtureCharacterVersion(repo, userID, node)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func storyboardAdapter(_ ...*Host) *storyboardagent.Adapter {
	adapter, err := canvasruntime.NewStoryboardAdapter(step17StoryboardFixtureHost{canvasruntime.ReadProjection{Characters: projectagent.CharacterReadHost{}}})
	if err != nil {
		panic(err)
	}
	return adapter
}

type step17StoryboardInputFixture struct{ repo *repository.Repository }

func (h step17StoryboardInputFixture) StoryboardProject(userID, canvasID string) (string, error) {
	row, err := h.repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return "", err
	}
	return row.ProjectID, nil
}
func (h step17StoryboardInputFixture) Reference(userID, projectID string, node json.RawMessage) (json.RawMessage, string, error) {
	return canvasruntime.ReadMediaReference(h.repo, userID, projectID, node)
}
func prepareCanvasStoryboardInput(_ context.Context, repo *repository.Repository, p identity.Principal, doc commands.Document, req tasks.SubmitRequest) (tasks.TaskRequest, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return req.Task, err
	}
	request, err := json.Marshal(req)
	if err != nil {
		return req.Task, err
	}
	raw, err = mediaflow.PrepareStoryboardInput(step17StoryboardInputFixture{repo}, p.OwnerID, req.Command.CanvasID, raw, request)
	if err != nil {
		return req.Task, err
	}
	var result tasks.TaskRequest
	err = json.Unmarshal(raw, &result)
	return result, err
}
func cloudAgentStoryboardFixtureCharacterVersion(repo *repository.Repository, userID string, node map[string]any) (map[string]any, error) {
	meta := cloudAgentNodeMetadata(node)
	id := stringValue(meta["characterAssetId"])
	state := map[string]any{"assetId": id}
	asset, err := repo.UserCharacterAsset(userID, id)
	if repo.IsMissing(err) {
		state["unavailable"] = true
		return state, nil
	}
	if err != nil {
		return nil, err
	}
	versionID := asset.PrimaryVersionID
	if stringValue(meta["characterVersionPolicy"]) == "pinned" {
		versionID = stringValue(meta["characterVersionId"])
	}
	state["versionId"], state["name"] = versionID, asset.Title
	character, err := projectagent.ResolveNode(repo, userID, canvasReadPortJSON(node))
	if err != nil {
		if !cloudAgentToolErrorIsBusiness(err) {
			return nil, err
		}
		state["unavailable"], state["issue"] = true, cloudAgentSafeToolError(err)
		return state, nil
	}
	state["card"] = character.Card
	if representation := character.ImageRepresentation(); representation != nil {
		resource, err := storyboardagent.ResourceVersion(repo, userID, representation.ResourceID)
		if err != nil {
			return nil, err
		}
		state["imageResource"] = resource
	}
	return state, nil
}
