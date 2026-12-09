package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"

	"gorm.io/gorm"
	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/canvas/contract"
	"yingce/backend/internal/canvas/mediaversions"
	"yingce/backend/internal/canvas/references"
	"yingce/backend/internal/canvas/storyboard"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	tasks "yingce/backend/internal/task/canvasbinding"
)

func validateCloudAgentStoryboardInput(arguments string, a cloudAgentMediaArgs) error {
	if a.StoryboardNodeID == "" && a.StoryboardRowID == "" {
		return nil
	}
	if a.StoryboardNodeID == "" || a.StoryboardRowID == "" {
		return cloudAgentFieldError("storyboardNodeId", "storyboard_input_conflict", "分镜输入需要同时指定表和行")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(arguments), &fields); err != nil {
		return err
	}
	for _, field := range []string{"prompt", "sourceNodeId", "referenceNodeIds", "referenceTransientIds", "durationSeconds"} {
		if _, ok := fields[field]; ok {
			return cloudAgentFieldError(field, "storyboard_input_conflict", "分镜输入由行字段确定，请移除重复的 "+field)
		}
	}
	return nil
}

func resolveCloudAgentStoryboardGeneration(doc map[string]any, a cloudAgentMediaArgs) (cloudAgentMediaArgs, tasks.Consumer, error) {
	if a.StoryboardNodeID == "" && a.StoryboardRowID == "" {
		return a, tasks.Consumer{}, nil
	}
	if !references.Enabled(doc) {
		return a, tasks.Consumer{}, cloudAgentFieldError("storyboardNodeId", "reference_migration_required", "请先在画布中规范化历史引用")
	}
	if a.StoryboardNodeID == "" || a.StoryboardRowID == "" || (a.Mode != "image" && a.Mode != "video") {
		return a, tasks.Consumer{}, kernel.BadAuthRequest("分镜生成需要表、行及 image/video 模式")
	}
	row, err := cloudAgentStoryboardGenerationRow(doc, a)
	if err != nil {
		return a, tasks.Consumer{}, err
	}
	resolved, err := references.Resolve(doc, references.Scope{Kind: "storyboard-row", NodeID: a.StoryboardNodeID, RowID: a.StoryboardRowID, Mode: a.Mode}, capability.BuiltinRegistry())
	if err != nil {
		return a, tasks.Consumer{}, storyboardAdapter().ReferenceError(err)
	}
	a.ResolvedBindings = resolved.Bindings
	a.ReferenceNodeIDs = []string{}
	if a.Mode == "video" {
		seconds, _ := row["durationSeconds"].(float64)
		a.Duration = int(seconds)
	}
	a.Prompt, _ = cloudAgentStoryboardEffectivePrompt(row, a.Mode)
	a, err = cloudAgentApplyStoryboardBindings(doc, a, resolved.Bindings)
	if err != nil {
		return a, tasks.Consumer{}, err
	}
	return a, tasks.Consumer{Kind: "storyboard", RowID: a.StoryboardRowID, Field: a.Mode + "NodeId", OutputNodeID: a.NodeID}, nil
}

// cloudAgentStoryboardGenerationRow 定位分镜表与目标行，并拒绝与已有输出绑定的冲突。
func cloudAgentStoryboardGenerationRow(doc map[string]any, a cloudAgentMediaArgs) (map[string]any, error) {
	_, board, _, err := storyboardagent.NodeFromDocument(doc, a.StoryboardNodeID)
	if err != nil {
		return nil, err
	}
	var row map[string]any
	for _, r := range creationMaps(board["rows"]) {
		if stringValue(r["id"]) == a.StoryboardRowID {
			row = r
			break
		}
	}
	if row == nil {
		return nil, kernel.BadAuthRequest("分镜行不存在")
	}
	if bound := stringValue(row[a.Mode+"NodeId"]); a.NodeID != "" && bound != "" && bound != a.NodeID {
		return nil, cloudAgentFieldError(a.Mode+"NodeId", "output_binding_conflict", "分镜已有输出归属，请续用空闲草稿或先明确解除原输出绑定")
	}
	return row, nil
}

// cloudAgentApplyStoryboardBindings 处理解析后的引用绑定：首帧未就绪直接拒绝，
// 源文本并入提示词，其余节点进入参考列表（最多 16 个）。
func cloudAgentApplyStoryboardBindings(doc map[string]any, a cloudAgentMediaArgs, bindings []contract.ReferenceBinding) (cloudAgentMediaArgs, error) {
	nodes := map[string]map[string]any{}
	for _, node := range creationMaps(doc["nodes"]) {
		nodes[stringValue(node["id"])] = node
	}
	for _, binding := range bindings {
		if binding.Role == "first-frame" {
			status := stringValue(cloudAgentNodeMetadata(nodes[binding.NodeID])["status"])
			if status == "loading" || status == "error" {
				return a, kernel.BadAuthRequest("分镜首帧尚未就绪")
			}
		}
		if binding.Role == "source-text" {
			content := strings.TrimSpace(stringValue(cloudAgentNodeMetadata(nodes[binding.NodeID])["content"]))
			if content != "" {
				a.Prompt += "\n\n" + content
			}
		} else {
			a.ReferenceNodeIDs = append(a.ReferenceNodeIDs, binding.NodeID)
		}
	}
	if len(a.ReferenceNodeIDs) > 16 {
		return a, kernel.BadAuthRequest("参考节点最多 16 个；请在分镜中调整素材")
	}
	return a, nil
}

func cloudAgentStoryboardEffectivePrompt(row map[string]any, mode string) (string, string) {
	field := "imageGenerationPrompt"
	if mode == "video" {
		field = "videoMotionPrompt"
	}
	if prompt := strings.TrimSpace(stringValue(row[field])); prompt != "" {
		return prompt, field
	}
	if prompt := strings.TrimSpace(stringValue(row["plotDescription"])); prompt != "" {
		return prompt, "plotDescription"
	}
	return "", "none"
}

func cloudAgentMediaCallArguments(a cloudAgentMediaArgs) ([]byte, error) {
	raw, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	cloudAgentStripInternalSelection(fields)
	if a.StoryboardNodeID != "" {
		for _, key := range []string{"prompt", "sourceNodeId", "referenceNodeIds", "referenceTransientIds", "durationSeconds"} {
			delete(fields, key)
		}
	}
	return json.Marshal(fields)
}

func (s *Service) resolveCloudAgentStoryboardArgs(run *model.CloudAgentExecution, state *cloudAgentRuntime, callID, arguments string, a cloudAgentMediaArgs) (cloudAgentMediaArgs, error) {
	if err := validateCloudAgentStoryboardInput(arguments, a); err != nil {
		return a, err
	}
	if a.StoryboardNodeID == "" {
		return a, nil
	}
	principal, err := cloudAgentPrincipal(s.repo, run, identity.CapabilityRead)
	if err != nil {
		return a, err
	}
	cs, _ := s.CanvasCommandServices()
	snapshot, err := cs.ReadSnapshot(context.Background(), principal, state.Request.CanvasID)
	if err != nil {
		return a, err
	}
	a, _, err = resolveCloudAgentStoryboardGeneration(snapshot.Document, a)
	if err == nil {
		a, err = cloudAgentStoryboardOutputTarget(snapshot.Document, a, run.UserID, fmt.Sprintf("%s:%d:%s:%s", run.ID, state.Step, state.LastStepTaskID, callID))
	}
	return a, err
}

func cloudAgentStoryboardOutputTarget(doc map[string]any, a cloudAgentMediaArgs, userID, seed string) (cloudAgentMediaArgs, error) {
	if a.StoryboardNodeID == "" {
		return a, nil
	}
	_, _, rows, err := storyboardagent.NodeFromDocument(doc, a.StoryboardNodeID)
	if err != nil {
		return a, err
	}
	index := cloudAgentNodeIndex(rows, a.StoryboardRowID)
	if index < 0 {
		return a, kernel.BadAuthRequest("分镜行不存在")
	}
	row := rows[index]
	if a.NodeID == "" {
		a.NodeID = stringValue(row[a.Mode+"NodeId"])
		if a.NodeID == "" {
			a.NodeID = cloudAgentID(userID, "storyboard-output:"+a.StoryboardNodeID+":"+a.StoryboardRowID+":"+a.Mode+":"+seed)
		}
	}
	if a.Title == "" {
		a.Title = fmt.Sprintf("镜头 %v · %s", row["shotNumber"], map[string]string{"image": "关键帧", "video": "视频"}[a.Mode])
	}
	return a, nil
}

// Called within the existing Agent admission transaction, after billing/task
// persistence. The structured materializer owns all subsequent canvas writes.
func registerCloudAgentStoryboardTask(repo *repository.Repository, run *model.CloudAgentExecution, canvasID string, plan *cloudAgentMediaPlan, task *model.Task) error {
	epoch, err := repo.CommandEpoch(run.UserID, canvasID)
	if err != nil {
		return err
	}
	target := plan.Args.NodeID
	consumerValue := storyboard.ConsumerRef{}
	if plan.Args.StoryboardNodeID != "" {
		target = plan.Args.StoryboardNodeID
		consumerValue = storyboard.ConsumerRef{Kind: string(storyboard.Consumer), RowID: plan.Args.StoryboardRowID, Field: plan.Args.Mode + "NodeId", OutputNodeID: plan.Args.NodeID}
	}
	binding, err := storyboard.NewCanvasTaskBindingForTask(task, run.UserID, storyboard.CanvasBinding{
		CanvasID: canvasID, Epoch: epoch.Epoch, ActorID: run.UserID, ClientID: "agent:" + run.ID, OperationID: plan.CallID,
		TargetNodeID: target, Mode: plan.Args.Mode, Consumer: consumerValue, CreatedAt: time.Now(),
	})
	if err != nil {
		return err
	}
	if err = repo.InsertCanvasTaskBinding(binding); err != nil {
		return err
	}
	var input map[string]any
	if err = json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		return err
	}
	for _, field := range []string{"referenceImages", "referenceVideos", "referenceAudios"} {
		for _, ref := range creationMaps(input[field]) {
			if id := strings.TrimPrefix(stringValue(ref["storageKey"]), "resource:"); id != "" {
				if err = repo.SaveCanvasTaskResource(task.ID, run.UserID, id); err != nil {
					return err
				}
			}
		}
	}
	p, err := cloudAgentPrincipal(repo, run, identity.CapabilityRead, identity.CapabilityWrite)
	if err != nil {
		return err
	}
	cs, err := cloudAgentCanvasCommandService(repo)
	if err != nil {
		return err
	}
	snap, err := cs.ReadSnapshot(context.Background(), p, canvasID)
	if err != nil {
		return err
	}
	req := commands.Command{Protocol: 1, CanvasID: canvasID, DocumentEpoch: epoch.Epoch, ClientID: p.ClientID, OperationID: "media-version:" + task.ID, BaseRevision: snap.Revision}
	_, _, err = cs.ExecuteHostPolicy(context.Background(), p, req, commands.HostPolicy{RequireNormalizedReferences: true, CheckCommandVersions: true}, "task_submit", map[string]any{"taskId": task.ID, "intent": plan.Args.Intent}, false, func(tx *repository.Repository, doc commands.Document) (commands.Document, map[string]bool, error) {
		if err = projectCloudAgentMediaNode(tx, run.UserID, canvasID, doc, input, plan, task); err != nil {
			return nil, nil, err
		}
		nodes, _ := creationObjects(doc["nodes"])
		node := nodes[plan.Args.NodeID]
		scope, err := mediaversions.ScopeForNode(tx, run.UserID, canvasID, plan.Args.NodeID)
		if err != nil {
			return nil, nil, err
		}
		if err = mediaversions.CheckAdmission(tx, scope, node, plan.Args.Intent, task.ID); err != nil {
			return nil, nil, kernel.BadAuthRequest(err.Error())
		}
		base, err := mediaversions.Begin(node, *task, creationMaps(doc["nodes"]))
		if err != nil {
			return nil, nil, kernel.BadAuthRequest(err.Error())
		}
		// 提交时冻结当前版本：写回时若用户期间手动换过版本，新结果只进入历史（决定 3）。
		if err = tx.UpdateCanvasTaskBindingMediaVersion(task.ID, run.UserID, base.Encode()); err != nil {
			return nil, nil, err
		}
		if plan.Args.StoryboardNodeID != "" {
			_, _, rows, err := storyboardagent.NodeFromDocument(doc, plan.Args.StoryboardNodeID)
			if err != nil {
				return nil, nil, err
			}
			for _, row := range rows {
				if stringValue(row["id"]) == plan.Args.StoryboardRowID {
					row["taskId"], row["taskStatus"], row["status"] = task.ID, string(task.Status), "loading"
				}
			}
		}
		return doc, map[string]bool{"node:" + plan.Args.NodeID: true, "node:" + target: true}, nil
	})
	return err
}

func cloudAgentStoryboardConsumer(repo *repository.Repository, taskID string) (*model.CanvasTaskBinding, tasks.Consumer, error) {
	binding, err := repo.CanvasTaskBinding(taskID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, tasks.Consumer{}, nil
	}
	if err != nil {
		return nil, tasks.Consumer{}, err
	}
	var consumer tasks.Consumer
	if err = json.Unmarshal([]byte(binding.ConsumerJSON), &consumer); err != nil {
		return nil, consumer, err
	}
	if consumer.Kind != "storyboard" {
		return nil, consumer, nil
	}
	return binding, consumer, nil
}
func (s *Service) materializeCloudAgentStoryboardTask(task *model.Task) error {
	binding, err := s.repo.CanvasTaskBinding(task.ID)
	if s.repo.IsMissing(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if binding.OwnerID != task.UserID {
		return kernel.BadAuthRequest("任务画布归属不一致")
	}
	if _, lookupErr := s.repo.CanvasProjectForUser(task.UserID, binding.CanvasID); s.repo.IsMissing(lookupErr) {
		// Canvas deleted after submission: keep the result in the task center and
		// deliver it by notice instead of resurrecting the canvas or blocking the run.
		return nil
	} else if lookupErr != nil {
		return lookupErr
	}
	if err = s.repo.EnqueueCanvasMaterialization(task.ID); err != nil {
		return err
	}
	_, service := s.CanvasCommandServices()
	err = service.Materialize(context.Background(), task.ID)
	var output *commands.Error
	if errors.As(err, &output) && output.Reason == "result_resource_unavailable" {
		return nil
	}
	return err
}

func cloudAgentHasStoryboardTarget(task *model.Task) bool {
	var input struct {
		Metadata struct {
			StoryboardNodeID string `json:"storyboardNodeId"`
		} `json:"metadata"`
	}
	return json.Unmarshal([]byte(task.InputJSON), &input) == nil && input.Metadata.StoryboardNodeID != ""
}

func bindCloudAgentStoryboardOutput(repo *repository.Repository, userID string, doc map[string]any, a cloudAgentMediaArgs, task *model.Task) error {
	if a.StoryboardNodeID == "" {
		return nil
	}
	epoch, err := repo.CommandEpoch(userID, stringValue(doc["id"]))
	if err == nil {
		active, e := repo.ActiveCanvasTaskBindings(userID, stringValue(doc["id"]), epoch.Epoch)
		if e != nil {
			return e
		}
		for _, b := range active {
			if task != nil && b.TaskID == task.ID {
				continue
			}
			var c tasks.Consumer
			_ = json.Unmarshal([]byte(b.ConsumerJSON), &c)
			if b.TargetNodeID == a.StoryboardNodeID && c.RowID == a.StoryboardRowID {
				return cpapp.CreationConflict("该分镜行已有活动任务")
			}
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if err = references.BindStoryboardOutput(doc, a.StoryboardNodeID, a.StoryboardRowID, a.Mode, a.NodeID); err != nil {
		return storyboardAdapter().ReferenceError(err)
	}
	if task != nil {
		_, board, _, _ := storyboardagent.NodeFromDocument(doc, a.StoryboardNodeID)
		for _, row := range creationMaps(board["rows"]) {
			if stringValue(row["id"]) == a.StoryboardRowID {
				row["taskId"], row["taskStatus"], row["status"] = task.ID, string(task.Status), "loading"
			}
		}
	}
	return nil
}

func prepareCanvasStoryboardInput(_ context.Context, repo *repository.Repository, p identity.Principal, doc commands.Document, req tasks.SubmitRequest) (tasks.TaskRequest, error) {
	if !references.Enabled(doc) {
		return req.Task, cloudAgentFieldError("storyboardNodeId", "reference_migration_required", "请先在画布中规范化历史引用")
	}
	a, _, err := resolveCloudAgentStoryboardGeneration(doc, cloudAgentMediaArgs{Mode: req.Task.Mode, StoryboardNodeID: req.TargetNodeID, StoryboardRowID: req.Consumer.RowID, NodeID: req.Consumer.OutputNodeID})
	if err != nil {
		return req.Task, err
	}
	canvas, err := repo.CanvasProjectForUser(p.OwnerID, req.Command.CanvasID)
	if err != nil {
		return req.Task, err
	}
	nodes := map[string]map[string]any{}
	for _, n := range creationMaps(doc["nodes"]) {
		nodes[stringValue(n["id"])] = n
	}
	refs := map[string]any{}
	for _, id := range a.ReferenceNodeIDs {
		ref, field, err := cloudAgentMediaReference(repo, p.OwnerID, canvas.ProjectID, nodes[id])
		if err != nil {
			return req.Task, err
		}
		list, _ := refs[field].([]any)
		refs[field] = append(list, ref)
	}
	if err = validateCloudAgentMediaReferences(a.Mode, refs); err != nil {
		return req.Task, err
	}
	prompt, err := storyboardAdapter().ProviderPrompt(a.Prompt, a.ResolvedBindings, refs)
	if err != nil {
		return req.Task, err
	}
	prompt, err = agenttool.MediaReferencePrompt(prompt, cloudAgentPromptReferences(refs))
	if err != nil {
		return req.Task, err
	}
	config := map[string]any{}
	if original, ok := req.Task.Input["config"].(map[string]any); ok {
		for k, v := range original {
			config[k] = v
		}
	}
	if a.Mode == "video" {
		config["videoSeconds"] = strconv.Itoa(a.Duration)
	}
	metadata := map[string]any{"storyboardNodeId": a.StoryboardNodeID, "storyboardRowId": a.StoryboardRowID}
	applyStoryboardBindingMetadata(metadata, refs, a.ResolvedBindings)
	refs["mode"], refs["prompt"], refs["config"], refs["metadata"] = a.Mode, prompt, config, metadata
	resolved := req.Task
	resolved.Input = refs
	resolved.Prompt = prompt
	resolved.Operation = cloudAgentMediaOperation(a.Mode, refs)
	if a.Mode == "video" {
		metadata["videoEditOperation"] = resolved.Operation
	}
	return resolved, nil
}

func storyboardAdapter() *storyboardagent.Adapter {
	adapter, err := storyboardagent.New(storyboardagent.Host{
		CanvasHash: cloudAgentCanvasHash, CanvasContent: cloudAgentCanvasContent,
		FieldError: cloudAgentFieldError, JSONArgumentError: cloudAgentJSONArgumentError,
		ArgumentError:              func(err error) error { return canvasruntime.NewArgumentError(err) },
		SnapshotConflict:           cloudAgentSnapshotConflictError,
		ValidateReferenceMigration: validateCloudAgentReferenceMigration,
		SaveDocument:               saveCloudAgentDocument, CreateNode: createStoryboardAdapterNode,
		ReferenceResolver: func(repo *repository.Repository, userID, canvasID string, doc map[string]any) func(references.Scope) map[string]any {
			return newCloudAgentReferenceReader(repo, userID, canvasID, doc).resolve
		},
		CharacterVersion: cloudAgentStoryboardCharacterVersion,
		FullState: func(board map[string]any, count int) map[string]any {
			return cloudAgentStoryboardState(board, 0, cloudAgentProjectionDetail, count)
		},
		ComposeVideo: cloudAgentConnectionComposer,
	})
	if err != nil {
		panic(err)
	}
	return adapter
}

func createStoryboardAdapterNode(doc map[string]any, args storyboardagent.CreateArgs, rows []any) map[string]any {
	position, _ := cloudAgentArrangeAddNodePosition(doc, nil, agentCanvasOp{ID: args.NodeID, NodeType: "script", X: args.X, Y: args.Y}, nil)
	if args.X != nil {
		position.X, position.Y = *args.X, *args.Y
	}
	return creationAddedNode(cpapp.CreationCanvasOp{
		Type: "add_node", ID: args.NodeID, NodeType: "script", Title: args.Title, X: &position.X, Y: &position.Y,
		Metadata: mediaJSON(map[string]any{"storyboard": map[string]any{
			"rows": rows, "visibleColumns": capability.StoryboardDefaultColumnValues(), "referenceNodeIds": []any{},
		}}),
	})
}

func cloudAgentStoryboardCharacterVersion(repo *repository.Repository, userID string, node map[string]any) (map[string]any, error) {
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
	character, err := cloudAgentResolveCharacter(repo, userID, "", node)
	if err != nil {
		if !cloudAgentToolErrorIsBusiness(err) {
			return nil, err
		}
		state["unavailable"], state["issue"] = true, cloudAgentSafeToolError(err)
		return state, nil
	}
	state["card"] = character.Card
	if representation := character.imageRepresentation(); representation != nil {
		resource, err := storyboardagent.ResourceVersion(repo, userID, representation.ResourceID)
		if err != nil {
			return nil, err
		}
		state["imageResource"] = resource
	}
	return state, nil
}
