package shortplay

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

// 投送与收录。
//
// 投送：把作品资产绑到某一集，并在该集画布上投卡（已有卡只刷新）。
// 收录：自由画布上的一张局部卡升格成项目资产，再往目标集投一张新的域卡；
// 源卡原样不动。画布单项生图回写按 canvasId 反查集归属。

// PlaceAssetCards 投送若干张资产卡进某一集。
func (s *Service) PlaceAssetCards(userID, ref, episodeID string, req PlaceAssetRequest) (PlaceAssetResult, error) {
	if err := s.runtimeAvailable(); err != nil {
		return PlaceAssetResult{}, err
	}
	owner, err := s.RowForUser(userID, ref)
	if err != nil {
		return PlaceAssetResult{}, err
	}
	episode, err := s.store.ShortplayEpisodeByID(owner.ID, strings.TrimSpace(episodeID))
	if errors.Is(err, ErrNotFound) {
		return PlaceAssetResult{}, notFound("目标集不存在")
	}
	if err != nil {
		return PlaceAssetResult{}, err
	}
	if strings.TrimSpace(episode.CanvasID) == "" {
		return PlaceAssetResult{}, validation("目标集还没有画布，先点「进精修画布」再投送")
	}
	// 集行只记录画布地址；画布行在首次进入画布或首次写入时才建。投送前按需建出。
	if _, err := s.EnsureEpisodeCanvas(userID, owner.ID, episode.ID); err != nil {
		return PlaceAssetResult{}, err
	}
	rows, err := s.store.ShortplayAssets(owner.ID)
	if err != nil {
		return PlaceAssetResult{}, err
	}
	byID := make(map[int]model.ShortplayAsset, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	wanted := make([]int, 0, len(req.AssetIDs))
	seen := make(map[int]bool, len(req.AssetIDs))
	for _, id := range req.AssetIDs {
		if id <= 0 || seen[id] {
			continue
		}
		if _, ok := byID[id]; !ok {
			return PlaceAssetResult{}, validation(fmt.Sprintf("资产 %d 不属于这部短剧", id))
		}
		seen[id] = true
		wanted = append(wanted, id)
	}
	if len(wanted) == 0 {
		return PlaceAssetResult{}, validation("投送需要至少一个资产")
	}
	if err := s.bindAssetsToEpisode(owner, episode, wanted); err != nil {
		return PlaceAssetResult{}, err
	}
	// 重读：绑定会把集号并进行里，回执与卡片快照都要用最新行。
	rows, err = s.store.ShortplayAssets(owner.ID)
	if err != nil {
		return PlaceAssetResult{}, err
	}
	snapshots := CardSnapshots(rows)
	cards := make([]CardSnapshot, 0, len(wanted))
	for _, id := range wanted {
		if snapshot, ok := snapshots[id]; ok {
			cards = append(cards, snapshot)
		}
	}
	nodeIDs, err := s.placeCardsOnCanvas(owner.UserID, episode.CanvasID, cards)
	if err != nil {
		return PlaceAssetResult{}, err
	}
	numbers := SplitEpisodeNumbersJSON(reReadEpisodeNumbers(rows, wanted))
	return PlaceAssetResult{Placed: len(cards), NodeIDs: nodeIDs, EpisodeNumbers: numbers}, nil
}

// reReadEpisodeNumbers 取这次投送涉及资产的集号并集，供回执展示。
func reReadEpisodeNumbers(rows []model.ShortplayAsset, wanted []int) string {
	set := map[int]bool{}
	for _, row := range rows {
		for _, id := range wanted {
			if row.ID != id {
				continue
			}
			for _, number := range SplitEpisodeNumbersJSON(row.EpisodeNumbersJSON) {
				set[number] = true
			}
		}
	}
	numbers := make([]int, 0, len(set))
	for number := range set {
		numbers = append(numbers, number)
	}
	return EncodeInts(numbers)
}

// bindAssetsToEpisode 把一批资产绑到一集：集行的资产列表一次写入，
// 资产行的集号数组各自取并集。
func (s *Service) bindAssetsToEpisode(owner *model.Shortplay, episode *model.ShortplayEpisode, assetIDs []int) error {
	merged := EncodeInts(MergeInts(SplitEpisodeNumbersJSON(episode.AssetIDsJSON), assetIDs))
	if err := s.store.UpdateShortplayEpisodeAssetIDs(episode.ID, merged); err != nil {
		return err
	}
	for _, assetID := range assetIDs {
		if err := s.bindAssetEpisodeNumber(owner, episode, assetID); err != nil {
			return err
		}
	}
	return nil
}

// bindAssetEpisodeNumber 把集号并进资产行的集号数组（CAS 重试一次）。
func (s *Service) bindAssetEpisodeNumber(owner *model.Shortplay, episode *model.ShortplayEpisode, assetID int) error {
	for attempt := 0; attempt < 2; attempt++ {
		row, err := s.store.ShortplayAssetByID(owner.ID, assetID)
		if err != nil {
			return err
		}
		existing := SplitEpisodeNumbersJSON(row.EpisodeNumbersJSON)
		numbers := MergeInts(existing, []int{episode.Number})
		if len(numbers) == len(existing) {
			return nil
		}
		row.EpisodeNumbersJSON = EncodeInts(numbers)
		applied, err := s.store.UpdateShortplayAsset(row, row.Revision)
		if err != nil {
			return err
		}
		if applied {
			return nil
		}
	}
	return errors.New("资产集号绑定被并发修改，请重试")
}

// placeCardsOnCanvas 注入卡片并回读目标节点 ID。
func (s *Service) placeCardsOnCanvas(userID, canvasID string, cards []CardSnapshot) ([]string, error) {
	if err := s.runtime.Canvas().InjectCards(userID, canvasID, cards); err != nil {
		return nil, err
	}
	doc, err := s.canvasDocument(userID, canvasID)
	if errors.Is(err, ErrNotFound) {
		return nil, &ConflictError{Message: "目标集画布尚未建好，请先进入画布后再投送"}
	}
	if err != nil {
		return nil, err
	}
	wanted := make(map[int]bool, len(cards))
	for _, card := range cards {
		wanted[card.AssetID] = true
	}
	nodeIDs := make([]string, 0, len(cards))
	nodes, _ := doc["nodes"].([]any)
	for _, raw := range nodes {
		node, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if id := AssetCardID(node); wanted[id] {
			if nodeID, _ := node["id"].(string); nodeID != "" {
				nodeIDs = append(nodeIDs, nodeID)
				delete(wanted, id)
			}
		}
	}
	return nodeIDs, nil
}

// AdoptAsset 收录：局部卡 → 项目资产行 + 目标集上的一张新域卡。
func (s *Service) AdoptAsset(userID, ref string, req AdoptAssetRequest) (AdoptAssetResult, error) {
	if err := s.runtimeAvailable(); err != nil {
		return AdoptAssetResult{}, err
	}
	owner, err := s.RowForUser(userID, ref)
	if err != nil {
		return AdoptAssetResult{}, err
	}
	source, episode, err := s.adoptInputs(userID, owner, req)
	if err != nil {
		return AdoptAssetResult{}, err
	}
	if _, err := s.EnsureEpisodeCanvas(userID, owner.ID, episode.ID); err != nil {
		return AdoptAssetResult{}, err
	}
	rows, err := s.store.ShortplayAssets(owner.ID)
	if err != nil {
		return AdoptAssetResult{}, err
	}
	row, created, err := s.adoptAssetRow(owner, rows, source)
	if err != nil {
		return AdoptAssetResult{}, err
	}
	if err := s.bindAssetsToEpisode(owner, episode, []int{row.ID}); err != nil {
		return AdoptAssetResult{}, err
	}
	card, adopted, err := s.adoptCard(owner, row.ID, created, source)
	if err != nil {
		return AdoptAssetResult{}, err
	}
	nodeIDs, err := s.placeCardsOnCanvas(owner.UserID, episode.CanvasID, []CardSnapshot{card})
	if err != nil {
		return AdoptAssetResult{}, err
	}
	result := AdoptAssetResult{
		AssetID: card.AssetID, NodeID: firstString(nodeIDs), Created: created, ImageAdopted: adopted,
		Revision: card.Revision, Kind: card.Kind, Name: card.Name, EpisodeNumbers: card.EpisodeNumbers,
	}
	if !created {
		result.Note = "同作品同分类下已有同名资产，已复用它并绑定到本集；原有设定与已有的图都保持不变"
	}
	return result, nil
}

// adoptInputs 校验源画布/源卡/目标集，返回源卡投影与目标集。
func (s *Service) adoptInputs(userID string, owner *model.Shortplay, req AdoptAssetRequest) (adoptSource, *model.ShortplayEpisode, error) {
	sourceCanvasID := strings.TrimSpace(req.CanvasID)
	nodeID := strings.TrimSpace(req.NodeID)
	episodeID := strings.TrimSpace(req.EpisodeID)
	if sourceCanvasID == "" || nodeID == "" || episodeID == "" {
		return adoptSource{}, nil, validation("收录需要 canvasId（源画布）、nodeId（源卡）与 episodeId（目标集）")
	}
	canvas, err := s.store.CanvasProjectForUser(userID, sourceCanvasID)
	if errors.Is(err, ErrNotFound) {
		return adoptSource{}, nil, notFound("源画布不存在")
	}
	if err != nil {
		return adoptSource{}, nil, err
	}
	if _, linked, err := s.ByCanvas(userID, sourceCanvasID); err != nil {
		return adoptSource{}, nil, err
	} else if linked {
		return adoptSource{}, nil, validation("这张卡已经在集画布上，直接复制粘贴到目标集即可，不需要收录")
	}
	doc, err := s.canvasProjectDocument(canvas)
	if err != nil {
		return adoptSource{}, nil, validation("源画布内容无法解析，无法收录")
	}
	node, ok := documentNode(doc, nodeID)
	if !ok {
		return adoptSource{}, nil, notFound("源画布上找不到这张卡")
	}
	source, err := adoptSourceOf(node)
	if err != nil {
		return adoptSource{}, nil, err
	}
	episode, err := s.store.ShortplayEpisodeByID(owner.ID, episodeID)
	if errors.Is(err, ErrNotFound) {
		return adoptSource{}, nil, notFound("目标集不存在")
	}
	if err != nil {
		return adoptSource{}, nil, err
	}
	if strings.TrimSpace(episode.CanvasID) == "" {
		return adoptSource{}, nil, validation("目标集还没有画布，无法投射资产卡")
	}
	return source, episode, nil
}

// adoptCard 把源卡上的图带到目标资产行，再返回含最新 revision 与集号的卡片快照。
func (s *Service) adoptCard(owner *model.Shortplay, assetID int, created bool, source adoptSource) (CardSnapshot, bool, error) {
	adopted := false
	if source.ImageResourceID != "" {
		row, err := s.store.ShortplayAssetByID(owner.ID, assetID)
		if err != nil {
			return CardSnapshot{}, false, err
		}
		// 已有图不覆盖：那是别的集正在用的一张图。
		if created || strings.TrimSpace(row.ImageResourceID) == "" {
			applied, writeErr := s.store.ShortplayAssetImageWrite(owner.ID, assetID, AssetImageWrite{
				ResourceID: source.ImageResourceID, Prompt: "收录自画布局部卡",
			}, ImageAnyState())
			if writeErr != nil {
				return CardSnapshot{}, false, writeErr
			}
			adopted = applied
		}
	}
	fresh, err := s.store.ShortplayAssets(owner.ID)
	if err != nil {
		return CardSnapshot{}, false, err
	}
	card, ok := CardSnapshots(fresh)[assetID]
	if !ok {
		return CardSnapshot{}, false, errors.New("收录后的资产行读不回来，请重试")
	}
	card.EpisodeNumbers = SplitEpisodeNumbersJSON(reReadEpisodeNumbers(fresh, []int{assetID}))
	return card, adopted, nil
}

// adoptSource 是源卡的字段投影；只从节点快照取，不接受请求体覆盖。
type adoptSource struct {
	Kind            string
	Name            string
	Description     string
	Appearance      string
	Aliases         []string
	Voice           string
	Locked          bool
	ImageResourceID string
}

func documentNode(doc map[string]any, nodeID string) (map[string]any, bool) {
	nodes, ok := doc["nodes"].([]any)
	if !ok {
		return nil, false
	}
	for _, raw := range nodes {
		node, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if id, _ := node["id"].(string); id == nodeID {
			return node, true
		}
	}
	return nil, false
}

// adoptSourceOf 读节点上的局部卡字段；不是资产卡或没有分类时给可行动的拒绝。
func adoptSourceOf(node map[string]any) (adoptSource, error) {
	metadata, _ := node["metadata"].(map[string]any)
	if metadata == nil || stringValue(node["type"]) != AssetNodeType {
		return adoptSource{}, validation("请先选中一张资产卡（角色 / 道具 / 场景卡），只有它们能收录为项目资产")
	}
	if existing := MetadataAssetID(metadata["shortplayAssetId"]); existing > 0 {
		return adoptSource{}, validation(fmt.Sprintf("这张卡已经是项目资产（%d），不需要收录", existing))
	}
	kind := strings.TrimSpace(stringValue(metadata["shortplayAssetCategory"]))
	if kind == "" {
		return adoptSource{}, validation("这张卡还没有分类：先在卡上选「角色 / 道具 / 场景」，再收录")
	}
	if err := ValidateAssetKind(kind); err != nil {
		return adoptSource{}, validation(err.Error())
	}
	name := strings.TrimSpace(stringValue(node["title"]))
	if name == "" {
		return adoptSource{}, validation("这张卡没有名称：先给卡起个名字，再收录")
	}
	if len([]rune(name)) > 120 {
		return adoptSource{}, validation("资产名称不能超过 120 字")
	}
	return adoptSource{
		Kind:            kind,
		Name:            name,
		Description:     truncateText(stringValue(metadata["content"]), 2000),
		Appearance:      truncateText(stringValue(metadata["shortplayAssetAppearance"]), 2000),
		Aliases:         metadataStringList(metadata["shortplayAssetAliases"]),
		Voice:           strings.TrimSpace(stringValue(metadata["shortplayAssetVoice"])),
		Locked:          metadata["shortplayAssetLocked"] == true,
		ImageResourceID: strings.TrimSpace(stringValue(metadata["shortplayAssetImageResourceId"])),
	}, nil
}

// adoptAssetRow 建行或复用同分类同名行；复用时只绑集，不改设定、不换图。
func (s *Service) adoptAssetRow(owner *model.Shortplay, rows []model.ShortplayAsset, source adoptSource) (*model.ShortplayAsset, bool, error) {
	name := strings.TrimSpace(source.Name)
	if name == "" {
		return nil, false, validation("资产名称不能为空")
	}
	for index := range rows {
		if rows[index].Kind == source.Kind && strings.TrimSpace(rows[index].Name) == name && rows[index].DerivedFrom == 0 {
			return &rows[index], false, nil
		}
	}
	now := s.now()
	for attempt := 0; attempt < 2; attempt++ {
		row, buildErr := NewBaseAssetRow(owner.ID, NextAssetID(rows), UpsertAssetRequest{
			Kind: source.Kind, Name: name, Aliases: source.Aliases, Description: source.Description,
			Appearance: source.Appearance, Voice: source.Voice, Locked: source.Locked,
		})
		if buildErr != nil {
			return nil, false, validation(buildErr.Error())
		}
		row.Revision = 1
		row.EpisodeNumbersJSON = "[]"
		row.Position = NextAssetPosition(rows)
		row.CreatedAt, row.UpdatedAt = now, now
		if err := s.store.CreateShortplayAsset(&row); err == nil {
			return &row, true, nil
		} else if attempt == 0 && errors.Is(err, ErrAssetDuplicate) {
			if rows, err = s.store.ShortplayAssets(owner.ID); err != nil {
				return nil, false, err
			}
			continue
		}
	}
	return nil, false, errors.New("资产序号被并发占用，请重试收录")
}

// ApplyAssetImageFromCanvas 画布侧单项生图回写：按画布反查集归属后写资产表。
func (s *Service) ApplyAssetImageFromCanvas(userID, canvasID string, assetID int, resourceID string) (AssetSummary, bool, error) {
	binding, linked, err := s.ByCanvas(userID, canvasID)
	if err != nil {
		return AssetSummary{}, false, err
	}
	if !linked {
		return AssetSummary{}, false, validation("这张画布不是短剧分集画布，生成结果不写资产表")
	}
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return AssetSummary{}, false, validation("回写需要 resourceId")
	}
	resource, err := s.store.ResourceForUser(userID, resourceID)
	if errors.Is(err, ErrNotFound) {
		return AssetSummary{}, false, validation("资源不存在或不属于当前账号")
	}
	if err != nil {
		return AssetSummary{}, false, err
	}
	if resource.Kind != "image" || !strings.HasPrefix(resource.MimeType, "image/") || resource.Status != model.ResourceStatusReady {
		return AssetSummary{}, false, validation("回写只接受已就绪的图片资源")
	}
	owner, err := s.store.ShortplayByID(binding.ShortplayID)
	if err != nil {
		return AssetSummary{}, false, err
	}
	if owner.UserID != userID {
		return AssetSummary{}, false, notFound("短剧不存在")
	}
	applied, err := s.store.ShortplayAssetImageWrite(binding.ShortplayID, assetID, AssetImageWrite{
		ResourceID: resourceID, Prompt: "画布单项生成",
	}, ImageAnyState())
	if err != nil {
		return AssetSummary{}, false, err
	}
	resolved, err := s.ResolveAssetRow(binding.ShortplayID, assetID)
	if err != nil {
		return AssetSummary{}, false, err
	}
	return BuildAssetSummary(resolved), applied, nil
}

func metadataStringList(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return []string{}
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			result = append(result, strings.TrimSpace(text))
		}
	}
	return result
}

func truncateText(value string, limit int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit])
}

func firstString(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func stringValue(value any) string {
	text, _ := value.(string)
	return text
}

var _ = time.Now

func (s *Service) canvasDocument(userID, canvasID string) (map[string]any, error) {
	raw, err := s.store.CanvasDocumentRaw(userID, canvasID)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func (s *Service) canvasProjectDocument(canvas *model.CanvasProject) (map[string]any, error) {
	raw, err := s.store.CanvasDocumentForProjectRaw(canvas)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}
