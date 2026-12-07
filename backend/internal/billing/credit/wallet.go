package credit

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// CreditScale is the number of internal microcredits in one credit.
const CreditScale int64 = model.CreditScale

// WalletSummary is the public wallet page DTO.
type WalletSummary struct {
	Account model.CreditAccount       `json:"account"`
	Entries []model.CreditLedgerEntry `json:"entries"`
	Total   int64                     `json:"total"`
	Page    int                       `json:"page"`
	Limit   int                       `json:"pageSize"`
	Policy  PublicPolicy              `json:"policy"`
}

// RedeemBatchPage is the administrator redemption-batch page DTO.
type RedeemBatchPage struct {
	Batches []model.RedeemBatch `json:"batches"`
	Total   int64               `json:"total"`
	Page    int                 `json:"page"`
	Limit   int                 `json:"pageSize"`
}

// AdminRedeemCodeDetail is an administrator redemption-code row.
type AdminRedeemCodeDetail struct {
	ID                  string     `json:"id"`
	Code                string     `json:"code,omitempty"`
	CodeSuffix          string     `json:"codeSuffix"`
	Status              string     `json:"status"`
	RedeemedBy          string     `json:"redeemedBy,omitempty"`
	RedeemedUsername    string     `json:"redeemedUsername,omitempty"`
	RedeemedDisplayName string     `json:"redeemedDisplayName,omitempty"`
	RedeemedAt          *time.Time `json:"redeemedAt"`
	RedeemedIP          string     `json:"redeemedIp,omitempty"`
	ExpiresAt           *time.Time `json:"expiresAt"`
	AmountMicrocredits  int64      `json:"amountMicrocredits"`
}

// AdminRedeemCodePage is the administrator redemption-code page DTO.
type AdminRedeemCodePage struct {
	Batch              model.RedeemBatch       `json:"batch"`
	Codes              []AdminRedeemCodeDetail `json:"codes"`
	PlaintextAvailable bool                    `json:"plaintextAvailable"`
	Total              int64                   `json:"total"`
	Page               int                     `json:"page"`
	Limit              int                     `json:"pageSize"`
}

// CreateRedeemBatchRequest is the administrator batch-creation input.
type CreateRedeemBatchRequest struct {
	AmountMicrocredits int64      `json:"amountMicrocredits"`
	Count              int        `json:"count"`
	Note               string     `json:"note"`
	ExpiresAt          *time.Time `json:"expiresAt"`
}

// CreateRedeemBatchResult is the administrator batch-creation result.
type CreateRedeemBatchResult struct {
	Batch model.RedeemBatch `json:"batch"`
	Codes []string          `json:"codes"`
}

// AdminCreditAdjustmentRequest is the administrator adjustment input.
type AdminCreditAdjustmentRequest struct {
	AmountMicrocredits int64  `json:"amountMicrocredits"`
	Note               string `json:"note"`
}

// RedeemCodeRow is the storage-neutral administrator redemption-code row.
type RedeemCodeRow struct {
	ID                  string                 `json:"id"`
	CodeHash            string                 `json:"-"`
	CodeSuffix          string                 `json:"codeSuffix"`
	Status              model.RedeemCodeStatus `json:"status"`
	RedeemedBy          string                 `json:"redeemedBy,omitempty"`
	RedeemedUsername    string                 `json:"redeemedUsername,omitempty"`
	RedeemedDisplayName string                 `json:"redeemedDisplayName,omitempty"`
	RedeemedAt          *time.Time             `json:"redeemedAt"`
	RedeemedIP          string                 `json:"redeemedIp,omitempty"`
	ExpiresAt           *time.Time             `json:"expiresAt"`
	AmountMicrocredits  int64                  `json:"amountMicrocredits"`
}

// RewardStore is the narrow persistence port for idempotent credit grants.
type RewardStore interface {
	GrantCreditsOnce(userID string, entryType model.CreditLedgerType, amount int64, referenceKey string, note string) (*model.CreditAccount, bool, error)
	CreditLedgerReferenceExists(referenceKey string) (bool, error)
}

// WalletStore is the narrow persistence port for wallet pages.
type WalletStore interface {
	CreditAccount(userID string) (*model.CreditAccount, error)
	CreditLedger(userID string, entryType string, limit int, offset int) ([]model.CreditLedgerEntry, int64, error)
}

// NormalizePage applies the wallet page bounds.
func NormalizePage(page int, limit int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	return page, limit
}

// LoadWallet assembles a wallet page from the narrow wallet port.
func LoadWallet(store WalletStore, userID string, entryType string, page int, limit int, policy PublicPolicy, sanitizeNote func(string) string) (*WalletSummary, error) {
	page, limit = NormalizePage(page, limit)
	account, err := store.CreditAccount(userID)
	if err != nil {
		return nil, err
	}
	entries, total, err := store.CreditLedger(userID, strings.TrimSpace(entryType), limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	if sanitizeNote != nil {
		for index := range entries {
			if strings.TrimSpace(entries[index].Note) != "" {
				entries[index].Note = sanitizeNote(entries[index].Note)
			}
		}
	}
	return &WalletSummary{
		Account: *account,
		Entries: entries,
		Total:   total,
		Page:    page,
		Limit:   limit,
		Policy:  policy,
	}, nil
}

// GrantSignupBonus grants the configured signup reward idempotently.
func GrantSignupBonus(store RewardStore, userID string, amount int64) error {
	if userID == "" || amount == 0 {
		return nil
	}
	_, _, err := store.GrantCreditsOnce(userID, model.CreditLedgerSignupBonus, amount, "signup:"+userID, "新用户默认积分")
	return err
}

// GrantCheckinBonus grants one UTC-day check-in reward idempotently.
func GrantCheckinBonus(store RewardStore, userID string, amount int64, now time.Time) (*model.CreditAccount, bool, error) {
	day := now.UTC().Format("2006-01-02")
	return store.GrantCreditsOnce(userID, model.CreditLedgerCheckinBonus, amount, "checkin:"+userID+":"+day, "每日签到奖励")
}

// CheckedInToday reports whether the UTC-day reward key already exists.
func CheckedInToday(store RewardStore, userID string, now time.Time) (bool, error) {
	reference := "checkin:" + userID + ":" + now.UTC().Format("2006-01-02")
	return store.CreditLedgerReferenceExists(reference)
}

// Amount computes a rounded-up credit amount with explicit overflow checks.
func Amount(unitPrice int64, quantity int64, multiplierBPS int64) (int64, error) {
	if unitPrice < 0 || quantity <= 0 || multiplierBPS <= 0 {
		return 0, errors.New("积分计费参数无效")
	}
	if unitPrice > (1<<63-1)/quantity {
		return 0, errors.New("积分计费金额溢出")
	}
	base := unitPrice * quantity
	if base > ((1<<63-1)-9_999)/multiplierBPS {
		return 0, errors.New("积分计费金额溢出")
	}
	amount := (base*multiplierBPS + 9_999) / 10_000
	if amount < 0 {
		return 0, fmt.Errorf("积分计费金额无效：%d", amount)
	}
	return amount, nil
}

// NewRedeemCode returns a UUIDv4-shaped, lowercase 32-character redemption code.
func NewRedeemCode() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	return hex.EncodeToString(raw[:]), nil
}

// HashRedeemCode hashes a normalized redemption code for storage.
func HashRedeemCode(code string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(code))))
	return hex.EncodeToString(sum[:])
}

// NormalizeRedeemBatchRequest validates and normalizes batch creation.
func NormalizeRedeemBatchRequest(req CreateRedeemBatchRequest, now time.Time) (CreateRedeemBatchRequest, error) {
	if req.AmountMicrocredits <= 0 {
		return req, kernel.BadAuthRequest("兑换码积分必须大于 0")
	}
	if req.Count <= 0 || req.Count > 5000 {
		return req, kernel.BadAuthRequest("单批兑换码数量需为 1-5000")
	}
	if req.ExpiresAt != nil && !req.ExpiresAt.After(now) {
		return req, kernel.BadAuthRequest("兑换码过期时间必须晚于当前时间")
	}
	req.Note = kernel.TruncateRunes(strings.TrimSpace(req.Note), 500)
	return req, nil
}

// BuildRedeemBatch creates the batch, rows and plaintext codes before storage.
// Callback ports keep identifier generation and secret encryption outside credit.
func BuildRedeemBatch(req CreateRedeemBatchRequest, actorID string, now time.Time, newID func() string, encrypt func(string) (string, error)) (model.RedeemBatch, []model.RedeemCode, []string, error) {
	req, err := NormalizeRedeemBatchRequest(req, now)
	if err != nil {
		return model.RedeemBatch{}, nil, nil, err
	}
	batch := model.RedeemBatch{
		ID:                 newID(),
		AmountMicrocredits: req.AmountMicrocredits,
		Count:              req.Count,
		Note:               req.Note,
		CreatedBy:          actorID,
		ExpiresAt:          req.ExpiresAt,
	}
	codes := make([]string, 0, req.Count)
	items := make([]model.RedeemCode, 0, req.Count)
	for range req.Count {
		plain, err := NewRedeemCode()
		if err != nil {
			return model.RedeemBatch{}, nil, nil, err
		}
		codes = append(codes, plain)
		items = append(items, model.RedeemCode{
			ID:                 newID(),
			BatchID:            batch.ID,
			CodeHash:           HashRedeemCode(plain),
			CodeSuffix:         plain[len(plain)-4:],
			AmountMicrocredits: req.AmountMicrocredits,
			Status:             model.RedeemCodeUnused,
			ExpiresAt:          req.ExpiresAt,
		})
	}
	encodedCodes, err := json.Marshal(codes)
	if err != nil {
		return model.RedeemBatch{}, nil, nil, err
	}
	batch.CodesCipher, err = encrypt(string(encodedCodes))
	if err != nil {
		return model.RedeemBatch{}, nil, nil, err
	}
	return batch, items, codes, nil
}

// BuildAdminRedeemCodePage maps rows and hides ciphertext from the response.
func BuildAdminRedeemCodePage(batch model.RedeemBatch, rows []RedeemCodeRow, plainCodes []string, page int, limit int, total int64, now time.Time) AdminRedeemCodePage {
	plainByHash := make(map[string]string, len(plainCodes))
	for _, code := range plainCodes {
		plainByHash[HashRedeemCode(code)] = code
	}
	details := make([]AdminRedeemCodeDetail, 0, len(rows))
	for _, row := range rows {
		status := string(row.Status)
		if row.Status == model.RedeemCodeUnused && row.ExpiresAt != nil && !row.ExpiresAt.After(now) {
			status = "expired"
		}
		details = append(details, AdminRedeemCodeDetail{
			ID: row.ID, Code: plainByHash[row.CodeHash], CodeSuffix: row.CodeSuffix, Status: status,
			RedeemedBy: row.RedeemedBy, RedeemedUsername: row.RedeemedUsername, RedeemedDisplayName: row.RedeemedDisplayName,
			RedeemedAt: row.RedeemedAt, RedeemedIP: row.RedeemedIP, ExpiresAt: row.ExpiresAt, AmountMicrocredits: row.AmountMicrocredits,
		})
	}
	batch.CodesCipher = ""
	return AdminRedeemCodePage{
		Batch: batch, Codes: details, PlaintextAvailable: len(plainCodes) > 0,
		Total: total, Page: page, Limit: limit,
	}
}
