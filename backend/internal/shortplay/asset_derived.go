package shortplay

import (
	"errors"
	"fmt"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

// 衍生形象（造型）的写入规则：derived_from != 0 的行只走这里，基础资产规则在
// asset_types.go。父资产必须是同一作品下的基础角色；形象用 VariantName，显示名由
// 父名合成；别名、音色、分类继承父资产，不能单独指定；同一角色下形象名去重。
//
// 本文件只做纯规则与行组装，不碰数据库；父行读取、兄弟行查询与 CAS 写入由 Store 完成。

// ValidateDerivedParent 校验父资产可以作为衍生形象的基底。
func ValidateDerivedParent(parent *model.ShortplayAsset) error {
	if parent == nil {
		return errors.New("衍生形象必须指定父资产")
	}
	if parent.DerivedFrom != 0 {
		return errors.New("衍生形象不能再衍生：父资产必须是基础角色资产")
	}
	if parent.Kind != AssetCharacter {
		return errors.New("只有角色资产有衍生形象；道具与场景暂无多形态需求")
	}
	return nil
}

// ValidateDerivedWrite 校验一次衍生形象提交中不能单独指定的字段。
func ValidateDerivedWrite(parent *model.ShortplayAsset, req UpsertAssetRequest) error {
	if strings.TrimSpace(req.Name) != "" {
		return errors.New("衍生形象的名称用 variantName；显示名由父资产名合成")
	}
	if len(MergeAliases(nil, req.Aliases)) > 0 {
		return errors.New("衍生形象继承父资产的别名，不能单独设置")
	}
	if strings.TrimSpace(req.Voice) != "" {
		return errors.New("衍生形象继承父资产的音色，不能单独设置 voice")
	}
	if kind := strings.TrimSpace(req.Kind); kind != "" && parent != nil && kind != parent.Kind {
		return errors.New("衍生形象的分类继承父资产，不能单独指定")
	}
	return nil
}

// NewDerivedAssetRow 组装一条新的衍生资产行；id/position 由调用方按项目内序号分配。
func NewDerivedAssetRow(shortplayID string, id, position int, parent *model.ShortplayAsset, req UpsertAssetRequest) (model.ShortplayAsset, error) {
	if err := ValidateDerivedParent(parent); err != nil {
		return model.ShortplayAsset{}, err
	}
	if err := ValidateDerivedWrite(parent, req); err != nil {
		return model.ShortplayAsset{}, err
	}
	variantName := strings.TrimSpace(req.VariantName)
	if err := ValidateVariantName(parent, variantName); err != nil {
		return model.ShortplayAsset{}, err
	}
	return model.ShortplayAsset{
		ShortplayID:        shortplayID,
		ID:                 id,
		Kind:               parent.Kind,
		AliasesJSON:        "[]",
		Description:        strings.TrimSpace(req.Description),
		Appearance:         strings.TrimSpace(req.Appearance),
		Locked:             req.Locked,
		DerivedFrom:        parent.ID,
		VariantName:        variantName,
		RenderRule:         RenderRuleValue(req.RenderRule),
		Revision:           1,
		EpisodeNumbersJSON: "[]",
		Position:           position,
	}, nil
}

// ApplyDerivedAssetWrite 把一次更新写进已有衍生行的副本。
//
// 合同：衍生关系创建后不能改挂父资产；名称/别名/音色/分类继承父资产；空字符串不覆盖
// 已有设定；renderRule 为 nil 时保留原值，显式传入空串才清空。形象名去重由调用方在
// 写库前用 VariantNameAvailable 检查。
func ApplyDerivedAssetWrite(existing model.ShortplayAsset, parent *model.ShortplayAsset, req UpsertAssetRequest) (model.ShortplayAsset, error) {
	if req.DerivedFrom != 0 && req.DerivedFrom != existing.DerivedFrom {
		return model.ShortplayAsset{}, errors.New("衍生关系创建后不能改挂父资产")
	}
	if err := ValidateDerivedParent(parent); err != nil {
		return model.ShortplayAsset{}, err
	}
	if err := ValidateDerivedWrite(parent, req); err != nil {
		return model.ShortplayAsset{}, err
	}
	row := existing
	if variantName := strings.TrimSpace(req.VariantName); variantName != "" && variantName != existing.VariantName {
		if err := ValidateVariantName(parent, variantName); err != nil {
			return model.ShortplayAsset{}, err
		}
		row.VariantName = variantName
	}
	if value := strings.TrimSpace(req.Description); value != "" {
		row.Description = value
	}
	if value := strings.TrimSpace(req.Appearance); value != "" {
		row.Appearance = value
	}
	row.Locked = req.Locked
	if req.RenderRule != nil {
		row.RenderRule = strings.TrimSpace(*req.RenderRule)
	}
	return row, nil
}

// VariantNameAvailable 检查同一角色下形象名是否已被别的衍生行占用。skipID 是更新时排除自己。
func VariantNameAvailable(siblings []model.ShortplayAsset, variantName string, skipID int) error {
	key := production.NormalizeName(variantName)
	for _, sibling := range siblings {
		if sibling.ID == skipID || sibling.DerivedFrom == 0 {
			continue
		}
		if production.NormalizeName(sibling.VariantName) == key {
			return fmt.Errorf("形象名「%s」已被同一角色的另一套衍生形象使用", sibling.VariantName)
		}
	}
	return nil
}

// NextAssetPosition 在现有行之后追加展示位置，不回收已删除的序号。
func NextAssetPosition(rows []model.ShortplayAsset) int {
	max := 0
	for _, row := range rows {
		if row.Position > max {
			max = row.Position
		}
	}
	return max + 1
}

// RenderRuleValue 把可选 renderRule 归一成落库字符串；nil 或空串就是没有规则。
func RenderRuleValue(rule *string) string {
	if rule == nil {
		return ""
	}
	return strings.TrimSpace(*rule)
}

// ResolveAssetRows 把衍生行合成「父资产 + 本行覆盖」的读模型。
// 所有读资产的地方共用这里，避免各自拼 firstNonEmpty 拼出不同显示名。
func ResolveAssetRows(rows []model.ShortplayAsset) []model.ShortplayAsset {
	byID := make(map[int]*model.ShortplayAsset, len(rows))
	for index := range rows {
		byID[rows[index].ID] = &rows[index]
	}
	resolved := make([]model.ShortplayAsset, 0, len(rows))
	for index := range rows {
		row := rows[index]
		if row.DerivedFrom == 0 {
			resolved = append(resolved, row)
			continue
		}
		resolved = append(resolved, ResolveAsset(byID[row.DerivedFrom], &row))
	}
	return resolved
}
