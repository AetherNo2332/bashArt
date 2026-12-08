package shortplay

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

// W07 短剧资产的 Agent 读面与写面。
//
// 读面只返回 resourceId 与状态，不含下载凭证；写面只走既有审批链路：
// prepare 只做校验与预览、不落库；执行前重新 prepare。

// AgentAsset 是给模型看的资产投影。
type AgentAsset struct {
	ID             int      `json:"id"`
	Kind           string   `json:"kind"`
	Name           string   `json:"name"`
	Aliases        []string `json:"aliases"`
	Description    string   `json:"description,omitempty"`
	Appearance     string   `json:"appearance,omitempty"`
	Voice          string   `json:"voice,omitempty"`
	Locked         bool     `json:"locked"`
	Revision       int64    `json:"revision"`
	DerivedFrom    int      `json:"derivedFrom,omitempty"`
	VariantName    string   `json:"variantName,omitempty"`
	ImageStatus    string   `json:"imageStatus"`
	ImageVersion   int      `json:"imageVersion"`
	ImageResource  string   `json:"imageResourceId,omitempty"`
	AudioStatus    string   `json:"audioStatus,omitempty"`
	AudioVersion   int      `json:"audioVersion"`
	AudioResource  string   `json:"audioResourceId,omitempty"`
	EpisodeNumbers []int    `json:"episodeNumbers"`
}

// AgentAssetQuery 是读面的筛选条件。
type AgentAssetQuery struct {
	Query string `json:"query"`
	Kind  string `json:"kind"`
	Page  int    `json:"page"`
}

// ListAgentAssets 返回当前集画布所属作品的资产分页。
func (s *Service) ListAgentAssets(userID, canvasID string, query AgentAssetQuery) (map[string]any, error) {
	if strings.TrimSpace(canvasID) == "" {
		return nil, validation("短剧资产工具需要当前画布")
	}
	canvas, err := s.store.CanvasProjectForUser(userID, canvasID)
	if errors.Is(err, ErrNotFound) {
		return nil, validation("当前画布不存在")
	}
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(canvas.ProjectID) == "" {
		return map[string]any{"linked": false, "assets": []any{}, "note": "当前画布没有作品容器，不是短剧分集画布"}, nil
	}
	owner, err := s.store.ShortplayByProject(canvas.ProjectID)
	if errors.Is(err, ErrNotFound) {
		return map[string]any{"linked": false, "assets": []any{}, "note": "当前画布不属于短剧作品"}, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.store.ShortplayAssets(owner.ID)
	if err != nil {
		return nil, err
	}
	search := strings.ToLower(strings.TrimSpace(query.Query))
	kind := strings.TrimSpace(query.Kind)
	matched := make([]AgentAsset, 0, len(rows))
	for _, row := range rows {
		if kind != "" && row.Kind != kind {
			continue
		}
		if search != "" && !agentAssetMatches(row, search) {
			continue
		}
		matched = append(matched, AgentAssetView(row))
	}
	page := query.Page
	if page < 1 {
		page = 1
	}
	const perPage = 50
	start := (page - 1) * perPage
	if start > len(matched) {
		start = len(matched)
	}
	end := start + perPage
	if end > len(matched) {
		end = len(matched)
	}
	return map[string]any{
		"linked": true, "shortplayId": owner.ID, "total": len(matched), "page": page,
		"hasMore": end < len(matched), "assets": matched[start:end],
	}, nil
}

// AgentAssetView 把资产行投影成模型读面。
func AgentAssetView(row model.ShortplayAsset) AgentAsset {
	return AgentAsset{
		ID: row.ID, Kind: row.Kind, Name: row.Name, Aliases: SplitAliasesJSON(row.AliasesJSON),
		Description: row.Description, Appearance: row.Appearance, Voice: row.Voice, Locked: row.Locked,
		Revision: row.Revision, DerivedFrom: row.DerivedFrom, VariantName: row.VariantName,
		ImageStatus: row.ImageStatus, ImageVersion: row.ImageVersion, ImageResource: row.ImageResourceID,
		AudioStatus: row.AudioStatus, AudioVersion: row.AudioVersion, AudioResource: row.AudioResourceID,
		EpisodeNumbers: SplitEpisodeNumbersJSON(row.EpisodeNumbersJSON),
	}
}

func agentAssetMatches(row model.ShortplayAsset, query string) bool {
	if strings.Contains(strings.ToLower(row.Name), query) {
		return true
	}
	for _, alias := range SplitAliasesJSON(row.AliasesJSON) {
		if strings.Contains(strings.ToLower(alias), query) {
			return true
		}
	}
	return false
}

// CanvasIsShortplay 判断本轮画布是否属于当前账号的短剧作品。
func (s *Service) CanvasIsShortplay(userID string, canvas *model.CanvasProject) bool {
	if canvas == nil || strings.TrimSpace(canvas.ProjectID) == "" {
		return false
	}
	owner, err := s.store.ShortplayByProject(canvas.ProjectID)
	if err != nil || owner == nil {
		return false
	}
	return owner.UserID == userID
}

// AgentAssetArgs 是写工具的入参。
type AgentAssetArgs struct {
	Action      string   `json:"action"`
	AssetID     int      `json:"assetId"`
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	Aliases     []string `json:"aliases"`
	Description string   `json:"description"`
	Appearance  string   `json:"appearance"`
	Voice       string   `json:"voice"`
	Locked      *bool    `json:"locked"`
	AssetIDs    []int    `json:"assetIds"`
	OnlyMissing bool     `json:"onlyMissing"`
}

// ApprovalPreview 是服务端编写的审批说明，不授予任何能力。
type ApprovalPreview struct {
	Kind        string                `json:"kind"`
	Title       string                `json:"title"`
	Description string                `json:"description"`
	Items       []ApprovalPreviewItem `json:"items"`
}

// ApprovalPreviewItem 是一条审批条目。
type ApprovalPreviewItem struct {
	Operation     string `json:"operation"`
	NodeTitle     string `json:"nodeTitle,omitempty"`
	NodeType      string `json:"nodeType,omitempty"`
	NodeTypeLabel string `json:"nodeTypeLabel,omitempty"`
	Summary       string `json:"summary"`
}

// AgentAssetPlan 是一次写工具的校验结果。
type AgentAssetPlan struct {
	Args     AgentAssetArgs
	Owner    *model.Shortplay
	Episode  *model.ShortplayEpisode
	Existing *model.ShortplayAsset
	Assets   []model.ShortplayAsset
	Preview  ApprovalPreview
}

// AssetToolSchema 是 shortplay_asset 工具的参数契约。
func AssetToolSchema() map[string]any {
	str := func(description string) map[string]any {
		return map[string]any{"type": "string", "description": description}
	}
	return map[string]any{
		"action":      map[string]any{"type": "string", "enum": []string{"create", "update", "place", "image", "audio"}, "description": "create 建行；update 改设定/解锁；place 投送卡到本集；image/audio 入队生成"},
		"assetId":     map[string]any{"type": "integer", "minimum": 0, "description": "update 必填：项目内整数资产 id"},
		"kind":        map[string]any{"type": "string", "enum": []string{"character", "prop", "scene"}, "description": "create 必填；update 不可改分类"},
		"name":        str("create 必填；update 留空不改"),
		"aliases":     map[string]any{"type": "array", "maxItems": 16, "items": str("别称")},
		"description": str("叙事设定；update 留空不改"),
		"appearance":  str("可直接生图的外貌描述；update 留空不改"),
		"voice":       str("仅角色使用的音色描述；留空不改"),
		"locked":      map[string]any{"type": "boolean", "description": "true 锁定防自动重做；false 解锁；省略不改"},
		"assetIds":    map[string]any{"type": "array", "maxItems": 50, "items": map[string]any{"type": "integer"}, "description": "place 必填；image/audio 可省略表示全部"},
		"onlyMissing": map[string]any{"type": "boolean", "description": "image/audio：只排从未生成过的资产"},
	}
}

// PrepareAgentAsset 校验写工具并生成审批预览；不落库。
func (s *Service) PrepareAgentAsset(userID, canvasID, raw string) (*AgentAssetPlan, error) {
	var args AgentAssetArgs
	if err := decodeAgentArgs(raw, &args); err != nil {
		return nil, err
	}
	owner, episode, err := s.agentOwner(userID, canvasID)
	if err != nil {
		return nil, err
	}
	rows, err := s.store.ShortplayAssets(owner.ID)
	if err != nil {
		return nil, err
	}
	plan := &AgentAssetPlan{Args: args, Owner: owner, Episode: episode, Assets: rows}
	switch args.Action {
	case "create":
		return plan, prepareAgentCreate(plan)
	case "update":
		return plan, prepareAgentUpdate(plan)
	case "place":
		return plan, prepareAgentPlace(plan, rows)
	case "image", "audio":
		return plan, prepareAgentMedia(plan, rows)
	default:
		return nil, validation("action 只支持 create、update、place、image 或 audio")
	}
}

func prepareAgentCreate(plan *AgentAssetPlan) error {
	args := plan.Args
	if strings.TrimSpace(args.Name) == "" {
		return validation("create 需要资产名称")
	}
	if err := ValidateAssetKind(args.Kind); err != nil {
		return validation(err.Error())
	}
	plan.Preview = ApprovalPreview{
		Kind: "canvas_mutation", Title: "确认新建短剧资产",
		Description: fmt.Sprintf("Agent 准备在短剧《%s》里新建%s资产《%s》，并在本集画布上放置资产卡。批准后才会执行。", plan.Owner.ProjectID, AssetKindLabel(args.Kind), strings.TrimSpace(args.Name)),
		Items: []ApprovalPreviewItem{{
			Operation: "create_shortplay_asset", NodeTitle: strings.TrimSpace(args.Name),
			NodeType: AssetNodeType, NodeTypeLabel: "短剧资产卡",
			Summary: fmt.Sprintf("新建%s《%s》", AssetKindLabel(args.Kind), strings.TrimSpace(args.Name)),
		}},
	}
	return nil
}

func prepareAgentUpdate(plan *AgentAssetPlan) error {
	args := plan.Args
	if args.AssetID <= 0 {
		return validation("update 需要 assetId（项目内整数）")
	}
	row, err := planRow(plan, args.AssetID)
	if err != nil {
		return err
	}
	if row.DerivedFrom != 0 {
		return validation("衍生造型继承父资产，请在资产库编辑；该工具只改基础资产")
	}
	if args.Kind != "" && args.Kind != row.Kind {
		return validation("资产分类不可修改")
	}
	plan.Existing = row
	title := row.Name
	if strings.TrimSpace(args.Name) != "" {
		title = strings.TrimSpace(args.Name)
	}
	plan.Preview = ApprovalPreview{
		Kind: "canvas_mutation", Title: "确认修改短剧资产",
		Description: fmt.Sprintf("Agent 准备修改短剧资产 #%d《%s》的设定，并刷新本集画布上的资产卡。批准后才会执行。", row.ID, title),
		Items: []ApprovalPreviewItem{{
			Operation: "update_shortplay_asset", NodeTitle: title,
			NodeType: AssetNodeType, NodeTypeLabel: "短剧资产卡",
			Summary: fmt.Sprintf("修改资产 #%d《%s》", row.ID, title),
		}},
	}
	return nil
}

func prepareAgentPlace(plan *AgentAssetPlan, rows []model.ShortplayAsset) error {
	if plan.Episode == nil {
		return validation("place 只能在短剧分集画布使用")
	}
	requested, err := requestedAssets(rows, plan.Args.AssetIDs)
	if err != nil {
		return validation(err.Error())
	}
	if len(requested) == 0 {
		return validation("place 需要至少一个 assetId")
	}
	names := make([]string, 0, len(requested))
	for _, row := range requested {
		names = append(names, row.Name)
	}
	plan.Preview = ApprovalPreview{
		Kind: "canvas_mutation", Title: "确认投送资产卡",
		Description: fmt.Sprintf("Agent 准备把 %d 张资产卡投送到第 %d 集画布（%s）。已在本集的卡只刷新，不叠第二张。批准后才会执行。", len(requested), plan.Episode.Number, strings.Join(names, "、")),
		Items: []ApprovalPreviewItem{{
			Operation: "place_shortplay_assets", NodeTypeLabel: "短剧资产卡",
			Summary: fmt.Sprintf("投送 %d 张资产卡到第 %d 集", len(requested), plan.Episode.Number),
		}},
	}
	return nil
}

func prepareAgentMedia(plan *AgentAssetPlan, rows []model.ShortplayAsset) error {
	requested, err := requestedAssets(rows, plan.Args.AssetIDs)
	if err != nil {
		return validation(err.Error())
	}
	if len(plan.Args.AssetIDs) > 0 && len(requested) == 0 {
		return validation("指定的资产都不属于这部短剧")
	}
	label := "参考图"
	if plan.Args.Action == "audio" {
		label = "音色样本"
	}
	scope := "全部资产"
	if len(requested) > 0 {
		scope = fmt.Sprintf("%d 个指定资产", len(requested))
	}
	plan.Preview = ApprovalPreview{
		Kind: "canvas_mutation", Title: "确认入队" + label,
		Description: fmt.Sprintf("Agent 准备为%s入队%s生成。只入队，不直接提交付费任务；任务提交、准入与计费仍由调度器执行。", scope, label),
		Items: []ApprovalPreviewItem{{
			Operation: "queue_shortplay_" + plan.Args.Action, NodeTypeLabel: "短剧资产",
			Summary: fmt.Sprintf("入队%s：%s", label, scope),
		}},
	}
	return nil
}

func planRow(plan *AgentAssetPlan, assetID int) (*model.ShortplayAsset, error) {
	for index := range plan.Assets {
		if plan.Assets[index].ID == assetID {
			return &plan.Assets[index], nil
		}
	}
	return nil, fmt.Errorf("资产 %d 不属于这部短剧", assetID)
}

func requestedAssets(rows []model.ShortplayAsset, ids []int) ([]model.ShortplayAsset, error) {
	byID := make(map[int]model.ShortplayAsset, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	seen := make(map[int]bool, len(ids))
	result := make([]model.ShortplayAsset, 0, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		row, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("资产 %d 不属于这部短剧", id)
		}
		seen[id] = true
		result = append(result, row)
	}
	return result, nil
}

// ApplyAgentAsset 在检查点事务内执行批准后的动作。
func (s *Service) ApplyAgentAsset(userID, canvasID, raw string) (any, error) {
	plan, err := s.PrepareAgentAsset(userID, canvasID, raw)
	if err != nil {
		return nil, err
	}
	switch plan.Args.Action {
	case "create":
		return s.applyAgentCreate(plan)
	case "update":
		return s.applyAgentUpdate(plan)
	case "place":
		return s.applyAgentPlace(userID, plan)
	case "image", "audio":
		return s.applyAgentMedia(userID, plan)
	}
	return nil, validation("未知的短剧资产动作")
}

func (s *Service) applyAgentCreate(plan *AgentAssetPlan) (any, error) {
	args := plan.Args
	rows, err := s.store.ShortplayAssets(plan.Owner.ID)
	if err != nil {
		return nil, err
	}
	assetID := 0
	for index := range rows {
		if rows[index].DerivedFrom == 0 && rows[index].Kind == args.Kind && strings.TrimSpace(rows[index].Name) == strings.TrimSpace(args.Name) {
			assetID = rows[index].ID
			break
		}
	}
	if assetID == 0 {
		row, buildErr := NewBaseAssetRow(plan.Owner.ID, NextAssetID(rows), UpsertAssetRequest{
			Kind: args.Kind, Name: args.Name, Aliases: args.Aliases, Description: args.Description,
			Appearance: args.Appearance, Voice: args.Voice, Locked: args.Locked != nil && *args.Locked,
		})
		if buildErr != nil {
			return nil, validation(buildErr.Error())
		}
		row.Revision, row.Position = 1, NextAssetPosition(rows)
		row.EpisodeNumbersJSON = "[]"
		row.CreatedAt, row.UpdatedAt = time.Now(), time.Now()
		if err := s.store.CreateShortplayAsset(&row); err != nil {
			return nil, err
		}
		assetID = row.ID
	}
	return s.finishAgentAssetWrite(plan, assetID)
}

func (s *Service) applyAgentUpdate(plan *AgentAssetPlan) (any, error) {
	args, existing := plan.Args, plan.Existing
	locked := existing.Locked
	if args.Locked != nil {
		locked = *args.Locked
	}
	row, buildErr := ApplyBaseAssetWrite(*existing, UpsertAssetRequest{
		AssetID: existing.ID, Kind: existing.Kind, Name: args.Name, Aliases: args.Aliases,
		Description: args.Description, Appearance: args.Appearance, Voice: args.Voice, Locked: locked,
	})
	if buildErr != nil {
		return nil, validation(buildErr.Error())
	}
	applied, err := s.store.UpdateShortplayAsset(&row, existing.Revision)
	if err != nil {
		return nil, err
	}
	if !applied {
		return nil, &ConflictError{Message: "资产已被其他窗口修改，请重新读取后再试"}
	}
	return s.finishAgentAssetWrite(plan, existing.ID)
}

func (s *Service) applyAgentPlace(userID string, plan *AgentAssetPlan) (any, error) {
	result, err := s.PlaceAssetCards(userID, plan.Owner.ProjectID, plan.Episode.ID, PlaceAssetRequest{AssetIDs: plan.Args.AssetIDs})
	if err != nil {
		return nil, err
	}
	return map[string]any{"action": "place", "placed": result.Placed, "nodeIds": result.NodeIDs, "episodeNumbers": result.EpisodeNumbers}, nil
}

func (s *Service) applyAgentMedia(userID string, plan *AgentAssetPlan) (any, error) {
	if plan.Args.Action == "audio" {
		result, err := s.QueueAssetAudio(userID, plan.Owner.ProjectID, QueueAssetAudioRequest{AssetIDs: plan.Args.AssetIDs, OnlyMissing: plan.Args.OnlyMissing})
		if err != nil {
			return nil, err
		}
		return map[string]any{"action": "audio", "queued": result.Queued, "reused": result.Reused, "skipped": result.Skipped, "jobIds": result.JobIDs, "note": "音色样本只入队；提交、准入与计费由调度器执行"}, nil
	}
	result, err := s.QueueAssetImages(userID, plan.Owner.ProjectID, QueueAssetImagesRequest{AssetIDs: plan.Args.AssetIDs, OnlyMissing: plan.Args.OnlyMissing})
	if err != nil {
		return nil, err
	}
	return map[string]any{"action": "image", "queued": result.Queued, "reused": result.Reused, "skipped": result.Skipped, "jobIds": result.JobIDs, "note": "参考图只入队；提交、准入与计费由调度器执行"}, nil
}

// finishAgentAssetWrite 绑集、刷新资产卡并返回回执。
func (s *Service) finishAgentAssetWrite(plan *AgentAssetPlan, assetID int) (any, error) {
	if plan.Episode != nil {
		if err := s.bindAssetsToEpisode(plan.Owner, plan.Episode, []int{assetID}); err != nil {
			return nil, err
		}
	}
	s.InjectAssetCards(plan.Owner.ID)
	fresh, err := s.store.ShortplayAssetByID(plan.Owner.ID, assetID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"action": plan.Args.Action, "assetId": fresh.ID, "kind": fresh.Kind, "name": fresh.Name,
		"locked": fresh.Locked, "revision": fresh.Revision, "shortplayId": plan.Owner.ID,
	}, nil
}

// agentOwner 按画布反查作品与分集；自由画布与跨账号画布都拒绝。
func (s *Service) agentOwner(userID, canvasID string) (*model.Shortplay, *model.ShortplayEpisode, error) {
	canvas, err := s.store.CanvasProjectForUser(userID, canvasID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil, validation("当前画布不存在或不属于当前账号")
	}
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(canvas.ProjectID) == "" {
		return nil, nil, validation("当前画布没有作品容器；资产工具只能在短剧分集画布使用")
	}
	owner, err := s.store.ShortplayByProject(canvas.ProjectID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil, validation("当前画布不属于短剧作品；资产工具只能在短剧分集画布使用")
	}
	if err != nil {
		return nil, nil, err
	}
	if owner.UserID != userID {
		return nil, nil, validation("画布归属校验失败")
	}
	episode, err := s.store.ShortplayEpisodeByCanvas(canvasID)
	if errors.Is(err, ErrNotFound) {
		return owner, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return owner, episode, nil
}

// decodeAgentArgs 是模型工具参数边界：拒绝非对象、未知字段与尾随 JSON。
func decodeAgentArgs(raw string, target any) error {
	data := bytes.TrimSpace([]byte(raw))
	if len(data) == 0 || data[0] != '{' {
		return validation("工具参数必须是单个 JSON 对象，不能是字符串、数组、null 或多个对象；无参数时传 {}")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return validation("工具参数 JSON 格式无效，请按参数规范修正后重试")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return validation("工具参数必须是单个 JSON 对象，不能是字符串、数组、null 或多个对象；无参数时传 {}")
	}
	return nil
}
