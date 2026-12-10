package shortplay

import (
	"encoding/json"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// 资产卡投送：把资产行渲染成集画布上的 `shortplay-asset` 节点。
//
// 卡片是资产表的只读投影；幂等、只改 nodes、无差异不写画布。
// 真正的 commands 提交由 CanvasCommitter 完成，本文件只做快照与文档合并。

const (
	AssetNodeType     = "shortplay-asset"
	assetCardWidth    = 264
	assetCardHeight   = 352
	assetCardGapX     = 48
	assetCardGapY     = 48
	assetCardColumns  = 4
	assetCardStoryGap = 120
)

// CardSnapshot 是注入一张卡所需的全部字段，只在服务端组装。
type CardSnapshot struct {
	AssetID        int
	Name           string
	Content        string
	Appearance     string
	Aliases        []string
	Voice          string
	Locked         bool
	Kind           string
	DerivedFrom    int
	VariantName    string
	RenderRule     string
	BaseImageStale bool
	ImageResource  string
	ImageVersion   int
	CoverURL       string
	ImageStatus    string
	AudioResource  string
	AudioURL       string
	AudioStatus    string
	AudioVersion   int
	BaseAudioStale bool
	Position       int
	// EpisodeNumbers 只在收录回执里使用，不落节点。
	EpisodeNumbers []int
	// Revision 是快照对应的表行版本，落成节点的 shortplayAssetRevision：回写 CAS 的令牌。
	Revision int64
}

// CardSnapshots 把资产行摊成快照；衍生行按父资产合成显示名与继承字段。
func CardSnapshots(rows []model.ShortplayAsset) map[int]CardSnapshot {
	byID := make(map[int]model.ShortplayAsset, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	snapshots := make(map[int]CardSnapshot, len(rows))
	for _, row := range rows {
		resolved := row
		if row.DerivedFrom != 0 {
			if parent, ok := byID[row.DerivedFrom]; ok {
				resolved = ResolveAsset(&parent, &row)
			}
		}
		status, cover := assetMedia(row.ImageResourceID, row.ImageStatus)
		audioStatus, audioURL := assetMedia(row.AudioResourceID, row.AudioStatus)
		snapshots[row.ID] = CardSnapshot{
			AssetID:        row.ID,
			Name:           resolved.Name,
			Content:        resolved.Description,
			Appearance:     resolved.Appearance,
			Aliases:        SplitAliasesJSON(resolved.AliasesJSON),
			Voice:          resolved.Voice,
			Locked:         row.Locked,
			Kind:           resolved.Kind,
			DerivedFrom:    row.DerivedFrom,
			VariantName:    row.VariantName,
			RenderRule:     firstNonEmpty(resolved.RenderRule, DefaultRenderRule),
			BaseImageStale: row.BaseImageStale,
			ImageResource:  row.ImageResourceID,
			ImageVersion:   row.ImageVersion,
			CoverURL:       cover,
			ImageStatus:    status,
			AudioResource:  row.AudioResourceID,
			AudioURL:       audioURL,
			AudioStatus:    audioStatus,
			AudioVersion:   row.AudioVersion,
			BaseAudioStale: row.BaseAudioStale,
			Position:       row.Position,
			Revision:       row.Revision,
		}
	}
	return snapshots
}

// assetMedia 归一「资源 + 状态」：有资源才算 ready；没资源只有在途状态值得透出。
func assetMedia(resourceID, status string) (string, string) {
	resourceID = strings.TrimSpace(resourceID)
	status = strings.TrimSpace(status)
	if resourceID == "" {
		if status == ImageQueued || status == ImageRunning {
			return status, ""
		}
		return "", ""
	}
	if status == "" {
		status = ImageReady
	}
	return status, assets.FileURL(resourceID)
}

// InjectAssetCards 把该作品各集已绑定的资产投成卡；幂等，失败只记录。
func (s *Service) InjectAssetCards(shortplayID string) {
	if s == nil || nilDependency(s.runtime) {
		return
	}
	owner, err := s.store.ShortplayByID(shortplayID)
	if err != nil {
		return
	}
	episodes, err := s.store.ShortplayEpisodes(shortplayID)
	if err != nil {
		slog.Warn("shortplay asset card inject skipped: episodes unreadable", "shortplay", shortplayID, "error", err)
		return
	}
	rows, err := s.store.ShortplayAssets(shortplayID)
	if err != nil {
		slog.Warn("shortplay asset card inject skipped: assets unreadable", "shortplay", shortplayID, "error", err)
		return
	}
	snapshots := CardSnapshots(rows)
	for _, episode := range episodes {
		ids := SplitEpisodeNumbersJSON(episode.AssetIDsJSON)
		if len(ids) == 0 || strings.TrimSpace(episode.CanvasID) == "" {
			continue
		}
		cards := make([]CardSnapshot, 0, len(ids))
		for _, id := range ids {
			if snapshot, ok := snapshots[id]; ok {
				cards = append(cards, snapshot)
			}
		}
		if err := s.runtime.Canvas().InjectCards(owner.UserID, episode.CanvasID, cards); err != nil {
			slog.Warn("shortplay asset card inject skipped", "canvas", episode.CanvasID, "error", err)
		}
	}
}

// InjectCardsIntoDocument 把卡片并进画布文档，返回是否有实际改动。
// 只改 nodes 一个键：connections / viewport / 前端私有字段原样保留。
func InjectCardsIntoDocument(doc map[string]any, cards []CardSnapshot, now time.Time) (bool, error) {
	if len(cards) == 0 {
		return false, nil
	}
	rawNodes, ok := doc["nodes"]
	if !ok || rawNodes == nil {
		rawNodes = []any{}
	}
	nodes, ok := rawNodes.([]any)
	if !ok {
		return false, errors.New("画布 nodes 不是数组")
	}
	ordered := make([]CardSnapshot, len(cards))
	copy(ordered, cards)
	sort.SliceStable(ordered, func(i, j int) bool {
		left, right := ordered[i], ordered[j]
		if rank := cardKindRank(left.Kind) - cardKindRank(right.Kind); rank != 0 {
			return rank < 0
		}
		if left.Position != right.Position {
			return left.Position < right.Position
		}
		return left.Name < right.Name
	})

	byAsset := make(map[int]map[string]any, len(nodes))
	occupied := make([]rect, 0, len(nodes))
	for _, raw := range nodes {
		node, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if id := AssetCardID(node); id > 0 {
			byAsset[id] = node
		}
		x, y := nodePosition(node)
		width, height := nodeSize(node)
		occupied = append(occupied, rect{x: x, y: y, w: width, h: height})
	}
	originX, originY := assetCardOrigin(nodes)

	changed := false
	row, col, lastKind := 0, 0, ""
	for _, card := range ordered {
		if card.Kind != lastKind {
			if lastKind != "" {
				row++
			}
			col, lastKind = 0, card.Kind
		}
		if node, exists := byAsset[card.AssetID]; exists {
			if refreshAssetCard(node, card) {
				changed = true
			}
		} else {
			x, y := placeAssetCard(occupied, originX, originY, col, row)
			node := assetCardNode(card, x, y, now)
			nodes = append(nodes, node)
			byAsset[card.AssetID] = node
			occupied = append(occupied, rect{x: x, y: y, w: assetCardWidth, h: assetCardHeight})
			changed = true
		}
		col++
		if col >= assetCardColumns {
			col, row = 0, row+1
		}
	}
	if !changed {
		return false, nil
	}
	doc["nodes"] = nodes
	return true, nil
}

func refreshAssetCard(node map[string]any, card CardSnapshot) bool {
	before, err := json.Marshal(node)
	if err != nil {
		return false
	}
	metadata, ok := node["metadata"].(map[string]any)
	if !ok {
		metadata = map[string]any{}
		node["metadata"] = metadata
	}
	node["title"] = card.Name
	applyCardMetadata(metadata, card)
	after, err := json.Marshal(node)
	if err != nil {
		return true
	}
	return string(before) != string(after)
}

func applyCardMetadata(metadata map[string]any, card CardSnapshot) {
	delete(metadata, "workflowKind")
	metadata["content"] = card.Content
	metadata["shortplayAssetId"] = card.AssetID
	metadata["shortplayAssetAliases"] = cardAliases(card.Aliases)
	metadata["shortplayAssetVoice"] = card.Voice
	metadata["shortplayAssetLocked"] = card.Locked
	metadata["shortplayAssetCategory"] = card.Kind
	metadata["shortplayAssetAppearance"] = card.Appearance
	metadata["shortplayAssetImageResourceId"] = card.ImageResource
	metadata["storageKey"] = cardStorageKey(card.ImageResource)
	metadata["shortplayAssetImageVersion"] = card.ImageVersion
	metadata["shortplayAssetCoverUrl"] = card.CoverURL
	metadata["shortplayAssetImageStatus"] = card.ImageStatus
	metadata["shortplayAssetDerivedFrom"] = card.DerivedFrom
	metadata["shortplayAssetVariantName"] = card.VariantName
	metadata["shortplayAssetRenderRule"] = card.RenderRule
	metadata["shortplayAssetBaseImageStale"] = card.BaseImageStale
	metadata["shortplayAssetAudioResourceId"] = card.AudioResource
	metadata["shortplayAssetAudioUrl"] = card.AudioURL
	metadata["shortplayAssetAudioStatus"] = card.AudioStatus
	metadata["shortplayAssetAudioVersion"] = card.AudioVersion
	metadata["shortplayAssetBaseAudioStale"] = card.BaseAudioStale
	metadata["shortplayAssetRevision"] = card.Revision
	metadata["status"] = "success"
	metadata["fontSize"] = 14
}

func assetCardNode(card CardSnapshot, x, y int, now time.Time) map[string]any {
	stamp := now.UTC().Format("2006-01-02T15:04:05.000Z")
	metadata := map[string]any{}
	applyCardMetadata(metadata, card)
	return map[string]any{
		"id":        kernel.NewID(),
		"type":      AssetNodeType,
		"title":     card.Name,
		"createdAt": stamp,
		"updatedAt": stamp,
		"position":  map[string]any{"x": float64(x), "y": float64(y)},
		"width":     float64(assetCardWidth),
		"height":    float64(assetCardHeight),
		"metadata":  metadata,
	}
}

func cardAliases(aliases []string) []string {
	if aliases == nil {
		return []string{}
	}
	return aliases
}

func cardStorageKey(resourceID string) string {
	if strings.TrimSpace(resourceID) == "" {
		return ""
	}
	return "resource:" + resourceID
}

func cardKindRank(kind string) int {
	switch kind {
	case AssetCharacter:
		return 0
	case AssetProp:
		return 1
	case AssetScene:
		return 2
	}
	return 3
}

// AssetCardID 读节点上的资产行 ID；0 即局部卡，不参与刷新。
func AssetCardID(node map[string]any) int {
	metadata, _ := node["metadata"].(map[string]any)
	if metadata == nil {
		return 0
	}
	return MetadataAssetID(metadata["shortplayAssetId"])
}

// MetadataAssetID 把 JSON 数字读成项目内资产 id。
func MetadataAssetID(value any) int {
	switch item := value.(type) {
	case float64:
		if item > 0 && item == float64(int(item)) {
			return int(item)
		}
	case int:
		if item > 0 {
			return item
		}
	case int64:
		if item > 0 {
			return int(item)
		}
	case json.Number:
		if id, err := item.Int64(); err == nil && id > 0 {
			return int(id)
		}
	}
	return 0
}

func assetCardOrigin(nodes []any) (int, int) {
	for _, raw := range nodes {
		node, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if metadata, _ := node["metadata"].(map[string]any); metadata["workflowKind"] != "story_input" {
			continue
		}
		x, y := nodePosition(node)
		width, _ := nodeSize(node)
		return x + width + assetCardStoryGap, y
	}
	return 0, 0
}

func nodePosition(node map[string]any) (int, int) {
	position, _ := node["position"].(map[string]any)
	return nodeNumber(position["x"]), nodeNumber(position["y"])
}

func nodeSize(node map[string]any) (int, int) {
	width := nodeNumber(node["width"])
	height := nodeNumber(node["height"])
	if width <= 0 {
		width = 240
	}
	if height <= 0 {
		height = 160
	}
	return width, height
}

func nodeNumber(value any) int {
	switch item := value.(type) {
	case float64:
		return int(item)
	case int:
		return item
	case int64:
		return int(item)
	case json.Number:
		if number, err := item.Int64(); err == nil {
			return int(number)
		}
	}
	return 0
}

type rect struct{ x, y, w, h int }

func placeAssetCard(occupied []rect, originX, originY, col, row int) (int, int) {
	for attempt := 0; attempt < 512; attempt++ {
		x := originX + col*(assetCardWidth+assetCardGapX)
		y := originY + row*(assetCardHeight+assetCardGapY)
		candidate := rect{x: x, y: y, w: assetCardWidth, h: assetCardHeight}
		if rectFree(occupied, candidate) {
			return x, y
		}
		col++
		if col >= assetCardColumns {
			col, row = 0, row+1
		}
	}
	return originX, originY
}

func rectFree(occupied []rect, candidate rect) bool {
	for _, existing := range occupied {
		if candidate.x < existing.x+existing.w+assetCardGapX/2 &&
			candidate.x+candidate.w+assetCardGapX/2 > existing.x &&
			candidate.y < existing.y+existing.h+assetCardGapY/2 &&
			candidate.y+candidate.h+assetCardGapY/2 > existing.y {
			return false
		}
	}
	return true
}
