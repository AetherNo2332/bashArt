package repository

import (
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

// Custom amounts are priced by the service. They have no inventory to reserve.
// A unique user/idempotency key still prevents duplicate orders during retries.
func (r *Repository) CreateDirectCreditPaymentOrder(order *model.PaymentOrder) (*model.PaymentOrder, bool, error) {
	result := r.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "user_id"}, {Name: "idempotency_key"}}, DoNothing: true}).Create(order)
	if result.Error != nil {
		return nil, false, result.Error
	}
	if result.RowsAffected == 1 {
		return order, true, nil
	}
	existing, err := r.PaymentOrderByIdempotency(order.UserID, order.IdempotencyKey)
	return existing, false, err
}
