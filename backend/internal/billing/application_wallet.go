package billing

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Application) Wallet(user *model.User, entryType string, page int, limit int) (*WalletSummary, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if user == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	if err := s.deps.Feature.RequireFeature("credits"); err != nil {
		return nil, err
	}
	policy, err := s.PublicCreditPolicy(user.ID)
	if err != nil {
		return nil, err
	}
	return LoadWallet(s.deps.Store, user.ID, entryType, page, limit, policy, s.deps.SanitizeNote)
}

func (s *Application) RedeemCredits(user *model.User, code string, redeemedIP string) (*model.CreditAccount, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if user == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	if err := s.deps.Feature.RequireFeature("credits"); err != nil {
		return nil, err
	}
	code = strings.ToLower(strings.TrimSpace(code))
	if len(code) != 32 {
		return nil, kernel.BadAuthRequest("兑换码无效或已使用")
	}
	account, err := s.deps.Store.RedeemCode(user.ID, HashRedeemCode(code), kernel.TruncateRunes(strings.TrimSpace(redeemedIP), 64))
	if errors.Is(err, ErrRedeemCodeInvalid) {
		return nil, kernel.BadAuthRequest("兑换码无效或已使用")
	}
	return account, err
}

func (s *Application) AdminCreateRedeemBatch(actor *model.User, req CreateRedeemBatchRequest) (*CreateRedeemBatchResult, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	batch, items, codes, err := BuildRedeemBatch(req, actor.ID, time.Now(), kernel.NewID, s.deps.EncryptSecret)
	if err != nil {
		return nil, err
	}
	// SQLite 只有一个写入器；批次生成串行进入短事务，避免并发生成占满连接池拖住全站读取。
	s.redeemBatchMu.Lock()
	defer s.redeemBatchMu.Unlock()
	if err := s.deps.Store.CreateRedeemBatch(&batch, items); err != nil {
		return nil, err
	}
	if err := s.appendAudit(actor, "redeem_batch.create", "redeem_batch", batch.ID, "创建兑换码批次", map[string]any{"count": batch.Count, "amountMicrocredits": batch.AmountMicrocredits}); err != nil {
		return nil, err
	}
	return &CreateRedeemBatchResult{Batch: batch, Codes: codes}, nil
}

func (s *Application) AdminRedeemCodePage(actor *model.User, batchID string, status string, page int, limit int) (*AdminRedeemCodePage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	batch, err := s.deps.Store.RedeemBatch(strings.TrimSpace(batchID))
	if err != nil {
		return nil, err
	}
	page, limit = normalizeFinancePage(page, limit)
	rows, total, err := s.deps.Store.AdminRedeemCodes(batch.ID, strings.TrimSpace(status), limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	plainCodes, err := s.redeemBatchPlainCodes(batch.CodesCipher)
	if err != nil {
		return nil, err
	}
	creditRows := make([]RedeemCodeRow, 0, len(rows))
	for _, row := range rows {
		creditRows = append(creditRows, RedeemCodeRow{
			ID: row.ID, CodeHash: row.CodeHash, CodeSuffix: row.CodeSuffix, Status: row.Status,
			RedeemedBy: row.RedeemedBy, RedeemedUsername: row.RedeemedUsername, RedeemedDisplayName: row.RedeemedDisplayName,
			RedeemedAt: row.RedeemedAt, RedeemedIP: row.RedeemedIP, ExpiresAt: row.ExpiresAt, AmountMicrocredits: row.AmountMicrocredits,
		})
	}
	projected := BuildAdminRedeemCodePage(*batch, creditRows, plainCodes, page, limit, total, time.Now())
	return &projected, nil
}

func (s *Application) redeemBatchPlainCodes(ciphertext string) ([]string, error) {
	if strings.TrimSpace(ciphertext) == "" {
		return nil, nil
	}
	encoded, err := s.deps.DecryptSecret(ciphertext)
	if err != nil {
		return nil, fmt.Errorf("兑换码批次密文无法解密：%w", err)
	}
	var codes []string
	if err := json.Unmarshal([]byte(encoded), &codes); err != nil {
		return nil, errors.New("兑换码批次密文内容无效")
	}
	return codes, nil
}

func (s *Application) AdminRedeemBatchPage(actor *model.User, query FinanceQuery) (*RedeemBatchPage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	page, limit := normalizeFinancePage(query.Page, query.Limit)
	items, total, err := s.deps.Store.AdminRedeemBatches(query.Keyword, query.Status, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	return &RedeemBatchPage{Batches: items, Total: total, Page: page, Limit: limit}, nil
}

func (s *Application) AdminAdjustCredits(actor *model.User, userID string, req AdminCreditAdjustmentRequest) (*model.CreditAccount, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if req.AmountMicrocredits == 0 {
		return nil, kernel.BadAuthRequest("调账积分不能为 0")
	}
	note := strings.TrimSpace(req.Note)
	if note == "" {
		return nil, kernel.BadAuthRequest("请填写调账原因")
	}
	if _, err := s.deps.Store.User(userID); err != nil {
		return nil, err
	}
	account, err := s.deps.Store.AdjustCredits(userID, actor.ID, req.AmountMicrocredits, kernel.TruncateRunes(note, 500))
	if errors.Is(err, ErrInsufficientCredits) {
		return nil, kernel.BadAuthRequest("用户可用积分不足，不能执行本次扣减")
	}
	if err != nil {
		return nil, err
	}
	if err := s.appendAudit(actor, "credits.adjust", "user", userID, "管理员调整用户积分", map[string]any{"amountMicrocredits": req.AmountMicrocredits, "note": kernel.TruncateRunes(note, 500)}); err != nil {
		return nil, err
	}
	return account, nil
}

func (s *Application) AdminBillingOrderPage(actor *model.User, query FinanceQuery) (*BillingOrderPage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	page, limit := normalizeFinancePage(query.Page, query.Limit)
	items, total, err := s.deps.Store.AdminBillingOrders(query.Status, query.Keyword, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	// 用户名随当前页按 ID 批量读取；不能依赖只含最近注册用户的 /admin/references。
	userIDs := make([]string, 0, len(items))
	for _, item := range items {
		userIDs = append(userIDs, item.UserID)
	}
	users, err := s.deps.Store.UsersByIDs(kernel.UniqueNonEmpty(userIDs))
	if err != nil {
		return nil, err
	}
	for index := range items {
		if user, exists := users[items[index].UserID]; exists {
			items[index].UserDisplayName = user.DisplayName
			items[index].UserAccount = user.Username
		}
	}
	return &BillingOrderPage{Orders: items, Total: total, Page: page, Limit: limit}, nil
}

func (s *Application) ResolveBillingOrder(actor *model.User, id string, req ResolveBillingRequest) (*model.BillingOrder, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	action, note, err := NormalizeResolveRequest(req)
	if err != nil {
		return nil, err
	}
	return s.resolveBillingOrder(actor, strings.TrimSpace(id), action, note)
}

func (s *Application) ResolveBillingOrders(actor *model.User, req ResolveBillingBatchRequest) (*ResolveBillingBatchResult, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	ids, action, note, err := NormalizeResolveBatchRequest(req)
	if err != nil {
		return nil, err
	}
	// 批量资金操作逐单提交并明确返回失败项，避免部分成功时给出整体成功的错误反馈。
	result := &ResolveBillingBatchResult{Failed: make([]ResolveBillingBatchFailure, 0)}
	for _, id := range ids {
		if _, err := s.resolveBillingOrder(actor, id, action, note); err != nil {
			result.Failed = append(result.Failed, ResolveBillingBatchFailure{ID: id, Message: err.Error()})
			continue
		}
		result.ResolvedCount++
	}
	return result, nil
}

func (s *Application) resolveBillingOrder(actor *model.User, id string, action string, note string) (*model.BillingOrder, error) {
	order, err := s.deps.Store.BillingOrder(id)
	if err != nil {
		return nil, err
	}
	resolved, err := NewLifecycle(s.deps.Store).Resolve(s.deps.Store, id, actor.ID, action, note)
	if err != nil {
		return nil, err
	}
	if err := s.appendAudit(actor, "billing.resolve", "user", order.UserID, "人工核对用户计费订单", map[string]any{"billingOrderId": id, "action": action, "note": kernel.TruncateRunes(note, 500)}); err != nil {
		return nil, err
	}
	return resolved, nil
}

func (s *Application) AdminDisableRedeemBatch(actor *model.User, batchID string) (int64, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return 0, err
	}
	if _, err := s.deps.Store.RedeemBatch(strings.TrimSpace(batchID)); err != nil {
		return 0, err
	}
	count, err := s.deps.Store.DisableRedeemBatch(batchID, time.Now())
	if err != nil {
		return 0, err
	}
	if count == 0 {
		return 0, kernel.BadAuthRequest("该批次没有可禁用的兑换码")
	}
	if err := s.appendAudit(actor, "redeem_batch.disable", "redeem_batch", batchID, "禁用批次内全部未使用兑换码", map[string]any{"disabledCount": count}); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *Application) AdminDisableRedeemCode(actor *model.User, batchID string, codeID string) error {
	if err := s.ready(); err != nil {
		return err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return err
	}
	disabled, err := s.deps.Store.DisableRedeemCode(batchID, codeID, time.Now())
	if err != nil {
		return err
	}
	if !disabled {
		return kernel.BadAuthRequest("兑换码不存在、已使用、已禁用或已过期")
	}
	return s.appendAudit(actor, "redeem_code.disable", "redeem_code", codeID, "禁用单个兑换码", map[string]any{"batchId": batchID})
}

func normalizeFinancePage(page, limit int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return page, limit
}

func (s *Application) appendAudit(actor *model.User, action, targetType, targetID, summary string, metadata any) error {
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	return s.deps.Audit(AuditRecord{Actor: actor, Action: action, TargetType: targetType, TargetID: targetID, Summary: summary, Metadata: encoded})
}
