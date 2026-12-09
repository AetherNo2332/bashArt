package ecommerceagent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"
	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// EcommerceStyleChoice is the style the user confirms: a recommended
// direction (optionally rewritten), a library preset ("preset:<key>",
// optionally rewritten) or the user's own style ("custom").
type EcommerceStyleChoice struct {
	DirectionID string `json:"directionId"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
}

// A typed style is expanded by the fast analysis model; past this bound the
// user's words are kept on the closest ready-made visual system instead.
const ecommerceCustomStyleTimeout = 25 * time.Second

type ecommerceStyleSelection struct {
	item               *model.EcommerceCreativeRecommendation
	directions         []StoredDirection
	choice             EcommerceStyleChoice
	preset             StylePreset
	id                 string
	index              int
	isPreset, isCustom bool
}

// SelectEcommerceCreativeStyle confirms the user's final style. A preset or a
// typed style is added to the recommendation as a new direction with its own
// strategy, so planning reads it exactly like a recommended direction.
func (s *CreativeApplication) SelectEcommerceCreativeStyle(ctx context.Context, userID, recommendationID string, choice EcommerceStyleChoice) (*DirectionSelection, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireFeature(); err != nil {
		return nil, err
	}
	choice.DirectionID, choice.Name, choice.Description = strings.TrimSpace(choice.DirectionID), strings.TrimSpace(choice.Name), strings.TrimSpace(choice.Description)
	if utf8.RuneCountInString(choice.Name) > 40 || utf8.RuneCountInString(choice.Description) > 500 {
		return nil, kernel.BadAuthRequest("风格名称最多 40 字，风格描述最多 500 字")
	}
	presetKey, isPreset := strings.CutPrefix(choice.DirectionID, "preset:")
	isCustom := choice.DirectionID == "custom"
	if !isPreset && !isCustom && choice.Name == "" && choice.Description == "" {
		return s.selectCreativeDirection(userID, recommendationID, choice.DirectionID)
	}
	item, err := s.repo.EcommerceRecommendation(userID, recommendationID)
	if err != nil {
		return nil, kernel.NotFound("推荐任务不存在")
	}
	var directions []StoredDirection
	if err := json.Unmarshal([]byte(item.DirectionsJSON), &directions); err != nil || len(directions) == 0 {
		return nil, kernel.BadAuthRequest("推荐任务数据损坏")
	}
	id, preset, err := ecommerceStyleChoiceIdentity(item.ID, choice, presetKey, isPreset, isCustom)
	if err != nil {
		return nil, err
	}
	index := creativeStyleDirectionIndex(directions, id)
	// A confirmed selection is final: a retry returns it as stored and never
	// runs the model again or swaps the style.
	if item.SelectedDirectionID != "" {
		if item.SelectedDirectionID != id || index < 0 {
			return nil, kernel.BadAuthRequest("该推荐任务已经选择了其他方向，请重新获取推荐")
		}
		return DirectionSelectionFromStored(item.ID, directions[index]), nil
	}
	if !isPreset && !isCustom && index < 0 {
		return nil, kernel.BadAuthRequest("创意方向不存在")
	}
	return s.applyEcommerceStyleChoice(ctx, userID, ecommerceStyleSelection{
		item: item, directions: directions, choice: choice, preset: preset,
		id: id, index: index, isPreset: isPreset, isCustom: isCustom,
	})
}

func (s *CreativeApplication) applyEcommerceStyleChoice(ctx context.Context, userID string, selection ecommerceStyleSelection) (*DirectionSelection, error) {
	item, directions, choice := selection.item, selection.directions, selection.choice
	id, index := selection.id, selection.index

	// The first direction carries the shared brief, facts, page count and ratio.
	shared := ecommerceStoredRecommendation(directions[0])
	base, rec, hint, mode, source := ecommerceStyleChoiceBase(selection)
	rewritten := selection.isCustom || (choice.Name != "" && choice.Name != rec.Label) || (choice.Description != "" && choice.Description != rec.Style)
	if !selection.isPreset && !rewritten {
		return s.selectCreativeDirection(userID, item.ID, id)
	}
	if rewritten {
		var reference *Recommendation
		if hint != nil {
			copied := *hint
			reference = &copied
		}
		rec = s.ecommerceCustomStyle(ctx, userID, base.Strategy["brief"], choice.Name, choice.Description, reference, rec)
	}
	rec.ID, rec.Pages, rec.AspectRatio, rec.NeedText = id, shared.Pages, shared.AspectRatio, shared.NeedText
	RepairStyleRecommendation(&rec)
	if !CompleteStyleRecommendation(rec) {
		return nil, kernel.BadAuthRequest("风格信息不完整，请补充风格描述后重试")
	}
	strategy, err := s.ecommerceStyleStrategy(userID, item, base, rec, mode)
	if err != nil {
		return nil, err
	}
	strategy["styleSource"] = source
	if rewritten {
		strategy["userStyle"] = map[string]any{"name": choice.Name, "description": choice.Description}
	}
	stored := StoredDirection{ID: id, Name: rec.Label, Summary: rec.Style + "；" + rec.Why, Tags: append(append([]string{}, rec.VisualSystem.Palette...), rec.AspectRatio), CategoryFit: base.CategoryFit, Visual: ecommerceDirectionVisualFrom(rec), Strategy: strategy}
	if index >= 0 {
		directions[index] = stored
	} else {
		directions = append(directions, stored)
	}
	raw, err := json.Marshal(directions)
	if err != nil {
		return nil, err
	}
	if err := s.repo.SelectEcommerceRecommendationStyle(userID, item.ID, id, string(raw)); err != nil {
		if errors.Is(err, ErrCreativeNotFound) {
			return nil, kernel.BadAuthRequest("该推荐任务已经选择了其他方向，请重新获取推荐")
		}
		return nil, err
	}
	slog.Info("ecommerce style selected", "recommendation", item.ID, "direction", id, "source", source, "rewritten", rewritten)
	return DirectionSelectionFromStored(item.ID, stored), nil
}

func ecommerceStyleChoiceIdentity(recommendationID string, choice EcommerceStyleChoice, presetKey string, isPreset, isCustom bool) (string, StylePreset, error) {
	var preset StylePreset
	switch {
	case isCustom:
		if choice.Name == "" && choice.Description == "" {
			return "", preset, kernel.BadAuthRequest("请填写风格名称或风格描述")
		}
		return recommendationID + "-custom", preset, nil
	case isPreset:
		var ok bool
		if preset, ok = StylePresetByKey(presetKey); !ok {
			return "", preset, kernel.BadAuthRequest("风格库中没有这个风格，请刷新后重试")
		}
		return recommendationID + "-style-" + preset.Key, preset, nil
	default:
		return choice.DirectionID, preset, nil
	}
}

func ecommerceStyleChoiceBase(selection ecommerceStyleSelection) (StoredDirection, Recommendation, *Recommendation, string, string) {
	item, choice, preset := selection.item, selection.choice, selection.preset
	directions, index := selection.directions, selection.index
	base := directions[0]
	switch {
	case selection.isPreset:
		preset = AdaptStylePreset(preset, item.ProductCategory)
		recommendation := preset.Recommendation()
		return base, recommendation, &recommendation, preset.Mode, "preset"
	case selection.isCustom:
		mode := "creative"
		matched, ok := MatchStylePreset(choice.Name + " " + choice.Description)
		if ok {
			mode = matched.Mode
		} else {
			matched, _ = StylePresetByKey(DefaultStylePresetKey)
		}
		recommendation := matched.Recommendation()
		var hint *Recommendation
		if ok {
			hint = &recommendation
		}
		return base, recommendation, hint, mode, "custom"
	default:
		base = directions[index]
		recommendation := ecommerceStoredRecommendation(base)
		return base, recommendation, &recommendation, WorkbenchDirectionModes[index%len(WorkbenchDirectionModes)], "edited"
	}
}

// ecommerceStoredRecommendation reads the direction a stored strategy was built
// from; older stored directions fall back to their public fields.
func ecommerceStoredRecommendation(direction StoredDirection) Recommendation {
	var rec Recommendation
	if raw, err := json.Marshal(direction.Strategy["direction"]); err == nil {
		_ = json.Unmarshal(raw, &rec)
	}
	if strings.TrimSpace(rec.Label) == "" {
		rec.Label = direction.Name
	}
	if strings.TrimSpace(rec.Style) == "" {
		rec.Style = direction.Summary
		if direction.Visual != nil && direction.Visual.Style != "" {
			rec.Style = direction.Visual.Style
		}
	}
	if rec.VisualSystem == nil && direction.Visual != nil {
		v := direction.Visual
		rec.Why = firstNonEmptyText(rec.Why, v.Why)
		rec.VisualSystem = &VisualSystem{Palette: append([]string{}, v.Palette...), Typography: v.Typography, Layout: v.Layout, Scene: v.Scene, Lighting: v.Lighting, Camera: v.Camera, Props: v.Props, ColorGrade: v.ColorGrade}
	}
	return rec
}

// ecommerceStyleStrategy copies the shared strategy of the recommendation and
// re-runs the direction skills, so the visual lock and copy tone follow the
// confirmed style instead of the direction it was copied from.
func (s *CreativeApplication) ecommerceStyleStrategy(userID string, item *model.EcommerceCreativeRecommendation, base StoredDirection, rec Recommendation, mode string) (map[string]any, error) {
	strategy := map[string]any{}
	raw, _ := json.Marshal(base.Strategy)
	if err := decodeCreativeJSON(raw, &strategy); err != nil {
		return nil, kernel.BadAuthRequest("推荐任务数据损坏")
	}
	strategy["direction"] = rec
	project, err := s.deps.Projects.EcommerceProject(userID, item.ProjectID)
	if err != nil {
		return nil, err
	}
	// The draft only refines the knowledge query; the category alone still works.
	var draft ecommercecatalog.Draft
	_ = json.Unmarshal([]byte(project.DraftJSON), &draft)
	req := ecommerceWorkbenchDirectionsRequest(item.ProjectID, draft)
	knowledgeRequest := req
	knowledgeRequest.Category = item.ProductCategory
	_, knowledge, err := s.CreativeContext(knowledgeRequest)
	if err != nil {
		return nil, err
	}
	analysis := RunProductAnalysis(ProductCategory(knowledgeRequest), req, knowledge)
	input := DirectionInput{Seed: DirectionSeed{Name: rec.Label, Summary: rec.Style, Mode: mode}}
	if rec.VisualSystem != nil {
		input.Palette, input.Lighting, input.Layout = rec.VisualSystem.Palette, rec.VisualSystem.Lighting, rec.VisualSystem.Layout
	}
	PlanDirectionInputs([]DirectionInput{input}, knowledge, analysis, "creative-directions")[0].Attach(strategy)
	return strategy, nil
}

// ecommerceCustomStyle expands a typed or rewritten style with the analysis
// model. Without a usable answer it keeps the user's words on the fallback
// visual system, so a confirmed choice never fails because of the model.
func (s *CreativeApplication) ecommerceCustomStyle(ctx context.Context, userID string, brief any, name, description string, hint *Recommendation, fallback Recommendation) Recommendation {
	cfg, err := s.deps.Provider.CreativeVisionSession(userID)
	if err == nil && cfg.Mode == "live" {
		callCtx, cancel := context.WithTimeout(ctx, ecommerceCustomStyleTimeout)
		defer cancel()
		started := time.Now()
		var rec Recommendation
		err = s.ecommerceChatJSON(callCtx, cfg, "custom-style", CustomStyleSystem, CustomStyleRequest(brief, name, description, hint), nil, &rec)
		if err == nil {
			RepairStyleRecommendation(&rec)
			if CompleteStyleRecommendation(rec) {
				if name != "" {
					rec.Label = name
				}
				slog.Info("ecommerce custom style expanded", "model", cfg.TextModel, "latencyMs", time.Since(started).Milliseconds())
				return rec
			}
			err = errors.New("模型返回的风格缺少配色或描述")
		}
		slog.Warn("ecommerce custom style fallback", "model", cfg.TextModel, "latencyMs", time.Since(started).Milliseconds(), "error", err)
	}
	if name != "" {
		fallback.Label = name
	}
	if description != "" {
		fallback.Style = description
	}
	return fallback
}

func firstNonEmptyText(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func creativeStyleDirectionIndex(directions []StoredDirection, id string) int {
	for i := range directions {
		if directions[i].ID == id {
			return i
		}
	}
	return -1
}
