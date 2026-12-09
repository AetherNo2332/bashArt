package application

import (
	"encoding/json"
	"fmt"
	"strings"

	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/ecommerceskills"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const ecommerceManagedSkillSettingPrefix = "ecommerce_managed_skill."

type EcommerceManagedSkill struct {
	ecommerceskills.ManagedSkill
	Enabled       bool   `json:"enabled"`
	AutoUpdate    bool   `json:"autoUpdate"`
	LastCheckedAt string `json:"lastCheckedAt"`
	SyncError     string `json:"syncError"`
}

func (s *Runtime) ecommerceManagedSkillPolicy() (map[string]bool, error) {
	settings, err := s.repo.SystemSettingsWithPrefix(ecommerceManagedSkillSettingPrefix, 1000)
	if err != nil {
		return nil, err
	}
	result := map[string]bool{}
	for _, setting := range settings {
		var value struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.Unmarshal([]byte(setting.ValueJSON), &value); err != nil {
			return nil, fmt.Errorf("电商技能设置损坏：%w", err)
		}
		result[strings.TrimPrefix(setting.Key, ecommerceManagedSkillSettingPrefix)] = value.Enabled
	}
	return result, nil
}

func (s *Runtime) EcommerceManagedSkills(actor *model.User) ([]EcommerceManagedSkill, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	policy, err := s.ecommerceManagedSkillPolicy()
	if err != nil {
		return nil, err
	}
	installed, err := s.ecommerceInstalledSkills()
	if err != nil {
		return nil, err
	}
	result := []EcommerceManagedSkill{}
	for _, skill := range ecommerceskills.ManagedCatalog() {
		enabled, exists := policy[skill.ID]
		if !exists {
			enabled = true
		}
		result = append(result, EcommerceManagedSkill{ManagedSkill: skill, Enabled: enabled})
	}
	for _, item := range installed {
		enabled, exists := policy[item.ID]
		if !exists {
			enabled = true
		}
		result = append(result, EcommerceManagedSkill{ManagedSkill: item.ManagedSkill, Enabled: enabled, AutoUpdate: item.AutoUpdate, LastCheckedAt: item.LastCheckedAt.Format("2006-01-02 15:04 UTC"), SyncError: item.SyncError})
	}
	return result, nil
}

func (s *Runtime) SetEcommerceManagedSkillEnabled(actor *model.User, id string, enabled bool) error {
	if err := s.Ready(); err != nil {
		return err
	}
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	found := false
	installed, err := s.ecommerceInstalledSkills()
	if err != nil {
		return err
	}
	for _, skill := range installed {
		found = found || skill.ID == id
	}
	for _, skill := range ecommerceskills.ManagedCatalog() {
		found = found || skill.ID == id
	}
	if !found {
		return kernel.BadAuthRequest("电商技能不存在")
	}
	raw, _ := json.Marshal(map[string]bool{"enabled": enabled})
	// Separate setting keys prevent concurrent switches on different skills
	// from overwriting one another's administrator choices.
	key := ecommerceManagedSkillSettingPrefix + id
	event, err := s.host.NewAudit(AuditInput{Actor: actor, Action: "ecommerce_skill.enabled", TargetType: "ecommerce_skill", TargetID: id, Summary: "更新电商技能开关", Metadata: raw})
	if err != nil {
		return err
	}
	if actor == nil || event == nil {
		return ErrUnavailable
	}
	return s.tx(func(tx StoreTxPort) error {
		if portNil(tx) {
			return ErrUnavailable
		}
		row := model.SystemSetting{Key: key, ValueJSON: string(raw), UpdatedBy: actor.ID}
		old, err := tx.SystemSettingOptional(key)
		if err != nil {
			return err
		}
		if old != nil {
			row.CreatedAt = old.CreatedAt
		}
		if err := tx.SaveSystemSetting(&row); err != nil {
			return err
		}
		return tx.AppendAdminAudit(event)
	})
}

func (s *Runtime) ecommerceManagedSkillBlock(draft EcommerceDraft, strategy map[string]any) (string, []ecommerceskills.ManagedInvocation, error) {
	policy, err := s.ecommerceManagedSkillPolicy()
	if err != nil {
		return "", nil, err
	}
	category := draft.Category
	if brief, ok := strategy["brief"].(map[string]any); ok {
		category = stringValue(brief["category"]) + " " + category
	}
	query := ecommerceagent.DraftKnowledgeRequest(draft)
	query.Category = category
	style := ecommerceagent.DirectionLabel(strategy, draft) + " " + draft.Style + " " + draft.StylePrompt
	if rec := strategy["direction"]; rec != nil {
		raw, err := json.Marshal(rec)
		if err != nil {
			return "", nil, err
		}
		style += " " + string(raw)
	}
	text := strings.Join([]string{category, draft.ProductName, draft.Description, draft.Instruction, draft.Claims, draft.Materials}, " ")
	if draft.ModelEnabled {
		text += " 模特"
	}
	roles := []string{}
	for _, ref := range draft.References {
		roles = append(roles, ref.Role)
	}
	if len(draft.LayoutReferences) > 0 || draft.LayoutReferenceID != "" {
		roles = append(roles, "layout")
	}
	noText := draft.NoText || draft.ImageType == "white" || draft.ImageType == "three-view" || (draft.CreativeOptions != nil && draft.CreativeOptions.TextMode == "none")
	match := ecommercecatalog.ResolveProduct(category, draft.ProductName)
	installed, err := s.ecommerceInstalledSkills()
	if err != nil {
		return "", nil, err
	}
	catalog := ecommerceskills.ManagedCatalog()
	for _, item := range installed {
		catalog = append(catalog, item.ManagedSkill)
	}
	calls, block := ecommerceskills.SelectCatalog(ecommerceskills.ManagedInput{RootID: match.Node.RootID, Category: ecommerceagent.ProductCategory(query), Text: text, ImageType: draft.ImageType, Platform: draft.Platform, ReferenceMode: draft.ReferenceMode, ReferenceRoles: roles, Style: style, PeopleAllowed: ecommerceagent.PeopleAllowed(draft), NoText: noText, HasSpecs: strings.TrimSpace(draft.Specifications+draft.Dimensions) != ""}, policy, catalog)
	context := ecommercecatalog.Context(match)
	if enabled, ok := policy["ecom-industry-"+match.Node.RootID]; ok && !enabled {
		context = ecommercecatalog.RoutingContext(match)
	}
	return context + block, calls, nil
}
