package analytics

import (
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Application) analyticsFinancialRecords(logs []model.ApiCallLog) (map[string]FinancialRecord, error) {
	ids := make([]string, 0, len(logs))
	for _, log := range logs {
		if log.Billable && log.BillingOrderID != "" {
			ids = append(ids, log.BillingOrderID)
		}
	}
	orders, err := s.billingOrders(kernel.UniqueNonEmpty(ids))
	if err != nil {
		return nil, err
	}
	return FinancialRecords(logs, orders, s.dependencies())
}

func (s *Application) billingOrders(ids []string) (map[string]model.BillingOrder, error) {
	rows, err := s.deps.Logs.BillingOrders(ids)
	if err != nil {
		return nil, err
	}
	result := make(map[string]model.BillingOrder, len(rows))
	for _, row := range rows {
		result[row.ID] = row
	}
	return result, nil
}
