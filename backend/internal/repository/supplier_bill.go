package repository

import (
	"errors"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

// SupplierBillsByAPICallLog 返回某次上游调用登记的对账记录，新的在前。
func (r *Repository) SupplierBillsByAPICallLog(apiCallLogID string) ([]model.SupplierBillReconciliation, error) {
	var rows []model.SupplierBillReconciliation
	err := r.db.Where("api_call_log_id = ?", apiCallLogID).
		Order("created_at desc, id desc").
		Find(&rows).Error
	return rows, err
}

// SupplierBillByIdentity 按业务唯一键（渠道 + 上游请求号 + 账单号）查一条记录；
// 不存在时返回 nil, nil，让调用方决定是新建还是报冲突。
func (r *Repository) SupplierBillByIdentity(channelID, providerRequestID, billReference string) (*model.SupplierBillReconciliation, error) {
	var row model.SupplierBillReconciliation
	err := r.db.Where(
		"channel_id = ? AND provider_request_id = ? AND bill_reference = ?",
		channelID, providerRequestID, billReference,
	).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *Repository) CreateSupplierBill(row *model.SupplierBillReconciliation) error {
	return r.db.Create(row).Error
}
