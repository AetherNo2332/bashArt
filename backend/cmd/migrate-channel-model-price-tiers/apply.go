package main

import (
	"fmt"
	"log"

	"yingce/backend/cmd/internal/modelmigration"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

// applyPriceTierPlans executes the reviewed plans in order. A failed plan stops
// the command before any later family is changed.
func applyPriceTierPlans(db *gorm.DB, repo *repository.Repository, svc *modelmigration.Service, actor *model.User, plans []familyPlan) error {
	for _, plan := range plans {
		// 已规范化且没有遗留 SKU 的家族只参与 dry-run 报告，不能在每次迁移时重发 revision，
		// 否则会无意义地改动已经稳定的前台能力和路由快照。
		if plan.alreadySynced && !plan.creatingLogical && len(plan.legacyLogicalModelIDs) == 0 && len(plan.legacyChannelModelIDs) == 0 {
			log.Printf("跳过已规范化模型家族 %s", plan.logicalModel.Code)
			continue
		}
		if !plan.alreadySynced {
			if err := repo.SaveChannelModelWithPriceTiers(&plan.channelModel, plan.priceTiers); err != nil {
				return fmt.Errorf("保存 %s 价格档失败：%w", plan.logicalModel.Code, err)
			}
		}
		logicalModelID := plan.logicalModel.ID
		if plan.creatingLogical {
			logicalModelID = ""
		}
		if !plan.alreadySynced || plan.creatingLogical {
			if _, err := svc.SaveAdminLogicalModel(actor, logicalModelID, logicalmodel.LogicalModelRequest{
				Code: plan.logicalModel.Code, Name: plan.logicalModel.Name, Icon: plan.logicalModel.Icon, Description: plan.logicalModel.Description,
				Capability: plan.channelModel.Capability, Enabled: plan.logicalModel.Enabled, SortOrder: plan.logicalModel.SortOrder,
				LegacyModelIDs: append(decodeLegacyModelIDs(plan.logicalModel.LegacyModelIDsJSON), plan.legacyLogicalModelIDs...), SourceChannelModelID: plan.channelModel.ID,
			}); err != nil {
				return fmt.Errorf("同步前台模型 %s 失败：%w", plan.logicalModel.Code, err)
			}
		}
		if err := deleteLegacySKURecords(db, plan); err != nil {
			return fmt.Errorf("删除 %s 的旧 SKU 失败：%w", plan.logicalModel.Code, err)
		}
		log.Printf("已同步 %s 到系统模型 %s", plan.logicalModel.Code, plan.channelModel.ModelKey)
	}
	return nil
}
