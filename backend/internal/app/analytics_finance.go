package app

import (
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/model"
)

// AnalyticsFinance 保留既有本地字段布局，与 analytics.Finance 逐字段一致；
// 汇总规则只在 analytics.AddFinancialRecord 维护一份。
type AnalyticsFinance struct {
	SettledOrders       int      `json:"settledOrders"`
	CostedOrders        int      `json:"costedOrders"`
	RevenueMicrocredits int64    `json:"revenueMicrocredits"`
	CostMicrocredits    int64    `json:"costMicrocredits"`
	ProfitMicrocredits  *int64   `json:"profitMicrocredits"`
	ProfitMargin        *float64 `json:"profitMargin"`
}

type analyticsFinancialRecord = analytics.FinancialRecord

func (finance *AnalyticsFinance) add(record analyticsFinancialRecord) {
	analytics.AddFinancialRecord((*analytics.Finance)(finance), record)
}

// analyticsFinancialRecords 只负责订单查询：账单快照与成本计算由 analytics 统一
// 处理，一个订单的重试、轮询不能重复计入收入。
func (s *Service) analyticsFinancialRecords(logs []model.ApiCallLog) (map[string]analyticsFinancialRecord, error) {
	ids := make([]string, 0, len(logs))
	for _, log := range logs {
		if log.Billable && log.BillingOrderID != "" {
			ids = append(ids, log.BillingOrderID)
		}
	}
	orders, err := s.repo.BillingOrdersByIDs(uniqueNonEmpty(ids))
	if err != nil {
		return nil, err
	}
	return analytics.FinancialRecords(logs, orders, analyticsDependencies())
}
