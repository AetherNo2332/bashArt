package app

import (
	"encoding/json"
	"fmt"
	"strings"

	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/mediaversions"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/repository"
)

func canvasCommandHandleRead(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Service) (any, error) {
	return canvasCommandHandleReadSnapshot(repo, userID, state, call, nil, services...)
}

// The observer receives the exact immutable document used to render the read.
// It must never reload the repository when recording delivered fields.
func canvasCommandHandleReadSnapshot(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, observe func(*canvasruntime.CanvasCommandFS, string), services ...*Service) (any, error) {
	var args struct {
		Command      string `json:"command"`
		SnapshotHash string `json:"snapshotHash"`
	}
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, canvasruntime.CloudAgentJSONArgumentError(err)
	}
	steps, err := canvasruntime.CanvasCommandCompile(args.Command)
	if err != nil {
		return nil, err
	}
	for _, step := range steps {
		if step.Sensitive() {
			return nil, canvasruntime.CanvasCommandError("command", "invalid_value", fmt.Sprintf("%s 是写命令，不能走只读通道；这是服务端分派缺陷，请报告", step.Name))
		}
	}
	canvas, _, doc, err := repo.CanvasDocumentMap(userID, state.Request.CanvasID)
	if err != nil {
		return nil, err
	}
	// 纵深防御：仓库已按 userID 取画布，这里再用画布域规则确认归属，空主体/跨用户 fail-closed。
	if err := agentadapter.AuthorizeCanvas(identity.Principal{ID: userID}, agentadapter.CanvasRef{CanvasID: canvas.ID, OwnerID: canvas.UserID}); err != nil {
		return nil, err
	}
	service := firstService(services...)
	var models *cloudAgentNodeModels
	if service != nil {
		models = newCloudAgentNodeModels(service, repo, userID)
	}
	fs, err := canvasruntime.NewCanvasCommandModelFS(state.Request.CanvasID, doc, canvas.Revision, models)
	if err != nil {
		return nil, err
	}
	outputs := make([]map[string]any, 0, len(steps))
	var combined strings.Builder
	runtime := canvasRuntimeContext(userID, state)
	for _, step := range steps {
		output, err := canvasruntime.CanvasCommandExecRead(repo, userID, &runtime, fs, step)
		if err != nil {
			return nil, err
		}
		outputs = append(outputs, map[string]any{"command": step.Name, "output": output})
		if combined.Len() > 0 {
			combined.WriteString("\n")
		}
		combined.WriteString(output)
	}
	text, _ := canvasruntime.CanvasCommandTruncate(combined.String(), 64<<10)
	if observe != nil {
		observe(fs, text)
	}
	return map[string]any{
		"canvasId": state.Request.CanvasID, "command": strings.TrimSpace(args.Command),
		"output": text, "steps": outputs, "snapshotHash": canvasruntime.CloudAgentCanvasHash(doc),
		"canvasRevision": canvas.Revision,
	}, nil
}

func firstService(services ...*Service) *Service {
	if len(services) > 0 {
		return services[0]
	}
	return nil
}

type canvasReadHost struct{}

var _ canvasruntime.ReadHost = canvasReadHost{}

func canvasReadAdapter() canvasruntime.ReadAdapter {
	return canvasruntime.ReadAdapter{Host: canvasReadHost{}}
}

func (canvasReadHost) CharacterView(repo *repository.Repository, userID, canvasID string, rawDoc, rawNode json.RawMessage, precise bool, view string) (json.RawMessage, error) {
	doc, node := canvasReadPortObject(rawDoc), canvasReadPortObject(rawNode)
	canvas, err := repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return nil, err
	}
	character, err := cloudAgentResolveCharacter(repo, userID, canvas.ProjectID, node)
	if err != nil {
		return canvasReadPortJSON(map[string]any{"available": false, "issue": canvasruntime.CloudAgentSafeToolError(err)}), nil
	}
	result := character.read(precise && view != "catalog")
	if view == "references" {
		delete(result, "definition")
	}
	cloudAgentCharacterSourceCandidates(result, doc)
	if precise {
		_, imageErr := cloudAgentCharacterImageReference(repo, userID, stringValue(node["id"]), character)
		result["imageReference"] = map[string]any{"ready": imageErr == nil}
		if imageErr != nil {
			result["imageReference"].(map[string]any)["issue"] = canvasruntime.CloudAgentSafeToolError(imageErr)
		}
		_, audioErr := cloudAgentCharacterAudioReference(repo, userID, stringValue(node["id"]), character)
		result["audioReference"] = map[string]any{"ready": audioErr == nil}
		if audioErr != nil {
			result["audioReference"].(map[string]any)["issue"] = canvasruntime.CloudAgentSafeToolError(audioErr)
		}
	}
	return canvasReadPortJSON(result), nil
}

func (canvasReadHost) GenerationIssue(repo *repository.Repository, userID, canvasID string, rawNode json.RawMessage, nodeType, generationMode string) (string, string) {
	node := canvasReadPortObject(rawNode)
	reason, issue := cloudAgentMediaTargetIssue(node, nodeType)
	if mediaversions.Supported(generationMode) {
		return cloudAgentMediaVersionTargetIssue(repo, userID, canvasID, node,
			cloudAgentMediaArgs{Mode: generationMode, NodeID: stringValue(node["id"])})
	}
	return reason, issue
}

func (canvasReadHost) OutputReference(repo *repository.Repository, userID string, rawNode json.RawMessage) (json.RawMessage, error) {
	reference, _, err := cloudAgentReference(repo, userID, canvasReadPortObject(rawNode))
	if err != nil {
		return nil, err
	}
	return canvasReadPortJSON(reference), nil
}

func (canvasReadHost) ReferenceView(repo *repository.Repository, userID, canvasID string, doc, node json.RawMessage) json.RawMessage {
	return canvasReadPortJSON(cloudAgentNodeReferenceView(repo, userID, canvasID, canvasReadPortObject(doc), canvasReadPortObject(node)))
}

func (canvasReadHost) UsageView(node json.RawMessage) json.RawMessage {
	return canvasReadPortJSON(cloudAgentNodeUsageView(canvasReadPortObject(node)))
}

func canvasReadPortObject(raw json.RawMessage) map[string]any {
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil {
		panic(err)
	}
	return object
}

func canvasReadPortJSON(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return raw
}
