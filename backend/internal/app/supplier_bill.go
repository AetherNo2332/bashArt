package app

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// 供应商账单对账：管理员把上游账单逐条登记到某次调用日志下，历史记录只增不改。
// 币种、金额与身份全在服务端校验；前端只做展示。

type SupplierBillInput struct {
	ProviderRequestID   string `json:"providerRequestId"`
	BillReference       string `json:"billReference"`
	EvidenceSHA256      string `json:"evidenceSha256"`
	Currency            string `json:"currency"`
	ActualCostMicros    int64  `json:"actualCostMicros"`
	EstimatedCostMicros int64  `json:"estimatedCostMicros"`
	EstimateAvailable   bool   `json:"estimateAvailable"`
	Note                string `json:"note"`
}

type SupplierBillView = model.SupplierBillReconciliation

const (
	supplierBillNoteMaxLength  = 500
	supplierBillRefMaxLength   = 160
	supplierBillBillMaxLength  = 120
	supplierBillCurrencyLength = 3
)

var supplierBillSHA256 = regexp.MustCompile(`^[a-f0-9]{64}$`)

// AdminSupplierBills 读取一次调用下已登记的对账记录。只读，不写审计。
func (s *Service) AdminSupplierBills(actor *model.User, apiCallLogID string) ([]SupplierBillView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if _, err := s.supplierBillCallLog(apiCallLogID); err != nil {
		return nil, err
	}
	return s.repo.SupplierBillsByAPICallLog(strings.TrimSpace(apiCallLogID))
}

// CreateSupplierBill 登记一条对账。同一业务身份重复登记返回冲突，不覆盖历史。
func (s *Service) CreateSupplierBill(actor *model.User, apiCallLogID string, in SupplierBillInput) (*SupplierBillView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	callLog, err := s.supplierBillCallLog(apiCallLogID)
	if err != nil {
		return nil, err
	}
	row, err := supplierBillRow(callLog, in)
	if err != nil {
		return nil, err
	}
	row.ActorID = actor.ID
	existing, err := s.repo.SupplierBillByIdentity(row.ChannelID, row.ProviderRequestID, row.BillReference)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, kernel.NewAppError(http.StatusConflict, "该账单已登记，历史对账不可覆盖")
	}
	if err := s.repo.CreateSupplierBill(row); err != nil {
		// 并发登记时唯一索引兜底；再查一次以区分真实写入失败与重复。
		if again, lookupErr := s.repo.SupplierBillByIdentity(row.ChannelID, row.ProviderRequestID, row.BillReference); lookupErr == nil && again != nil {
			return nil, kernel.NewAppError(http.StatusConflict, "该账单已登记，历史对账不可覆盖")
		}
		return nil, err
	}
	if err := s.appendAdminAudit(actor, "supplier_bill.create", "api_call_log", row.APICallLogID, "登记供应商账单："+row.BillReference, map[string]any{
		"channelId": row.ChannelID, "currency": row.Currency, "actualCostMicros": row.ActualCostMicros,
	}); err != nil {
		return nil, err
	}
	return row, nil
}

// supplierBillCallLog 取调用日志并做存在性与渠道校验；没有渠道的日志无法归属账单。
func (s *Service) supplierBillCallLog(apiCallLogID string) (*model.ApiCallLog, error) {
	apiCallLogID = strings.TrimSpace(apiCallLogID)
	if apiCallLogID == "" {
		return nil, kernel.NotFound("调用日志不存在")
	}
	callLog, err := s.repo.APICallLog(apiCallLogID)
	if err != nil {
		return nil, kernel.NotFound("调用日志不存在")
	}
	if strings.TrimSpace(callLog.ChannelID) == "" {
		return nil, kernel.NewAppError(http.StatusBadRequest, "该调用日志没有渠道，无法登记供应商账单")
	}
	return callLog, nil
}

// supplierBillRow 校验并归一输入。金额单位是微积分（1e-6），负数一律拒绝。
func supplierBillRow(callLog *model.ApiCallLog, in SupplierBillInput) (*model.SupplierBillReconciliation, error) {
	providerRequestID := strings.TrimSpace(in.ProviderRequestID)
	billReference := strings.TrimSpace(in.BillReference)
	if providerRequestID == "" && billReference == "" {
		return nil, kernel.NewAppError(http.StatusBadRequest, "上游请求号与账单号至少填一项")
	}
	if len(providerRequestID) > supplierBillRefMaxLength {
		return nil, kernel.NewAppError(http.StatusBadRequest, "上游请求号过长")
	}
	if len(billReference) > supplierBillBillMaxLength {
		return nil, kernel.NewAppError(http.StatusBadRequest, "账单号过长")
	}
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if len(currency) != supplierBillCurrencyLength || !isAlphaUpper(currency) {
		return nil, kernel.NewAppError(http.StatusBadRequest, "币种须为 3 位字母代码，例如 CNY 或 USD")
	}
	if in.ActualCostMicros < 0 || in.EstimatedCostMicros < 0 {
		return nil, kernel.NewAppError(http.StatusBadRequest, "金额不能为负数")
	}
	evidence := strings.ToLower(strings.TrimSpace(in.EvidenceSHA256))
	if evidence != "" && !supplierBillSHA256.MatchString(evidence) {
		return nil, kernel.NewAppError(http.StatusBadRequest, "原始文件 SHA-256 须为 64 位十六进制")
	}
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) > supplierBillNoteMaxLength {
		return nil, kernel.NewAppError(http.StatusBadRequest, "备注不能超过 500 字")
	}
	return &model.SupplierBillReconciliation{
		ID:                  kernel.NewID(),
		APICallLogID:        callLog.ID,
		ChannelID:           callLog.ChannelID,
		ProviderRequestID:   kernel.FirstNonEmpty(providerRequestID, callLog.RequestID),
		BillReference:       billReference,
		EvidenceSHA256:      evidence,
		Currency:            currency,
		ActualCostMicros:    in.ActualCostMicros,
		EstimatedCostMicros: in.EstimatedCostMicros,
		EstimateAvailable:   in.EstimateAvailable,
		Note:                note,
		ActorID:             callLog.UserID,
		CreatedAt:           time.Now().UTC(),
	}, nil
}

func isAlphaUpper(value string) bool {
	for _, r := range value {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return value != ""
}
