package payment

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

// MaxCreditsMicrocredits caps a single top-up grant at one billion credits.
const MaxCreditsMicrocredits int64 = 1_000_000_000 * model.CreditScale

// ProductRequest is the admin-facing top-up product document. Currency empty
// means "use the configured default top-up currency".
type ProductRequest struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Kind        model.TopupProductKind `json:"kind"`
	AmountFen   int64                  `json:"amountFen"`
	// Currency 为空时使用后台默认充值货币。
	Currency            string                  `json:"currency"`
	CreditsMicrocredits int64                   `json:"creditsMicrocredits"`
	StorageBytes        int64                   `json:"storageBytes"`
	StorageDurationDays int                     `json:"storageDurationDays"`
	Enabled             bool                    `json:"enabled"`
	SortOrder           int                     `json:"sortOrder"`
	SaleStrategy        model.TopupSaleStrategy `json:"saleStrategy"`
	PeriodDays          int                     `json:"periodDays"`
	PeriodPurchaseLimit int                     `json:"periodPurchaseLimit"`
	StockTotal          int64                   `json:"stockTotal"`
	SaleStartAt         *time.Time              `json:"saleStartAt"`
	SaleEndAt           *time.Time              `json:"saleEndAt"`
}

// ProductStock carries the locked stock figures of an existing product.
// Consumed units are preserved so an edit cannot silently restore sold stock.
type ProductStock struct {
	Consumed int64
}

// ProductKind treats legacy or empty values as credit products.
func ProductKind(kind model.TopupProductKind) model.TopupProductKind {
	if kind == model.TopupProductKindStorage {
		return kind
	}
	return model.TopupProductKindCredits
}

// SortProductsByCurrency puts products in the default currency first while
// keeping the repository ordering inside each currency.
func SortProductsByCurrency(products []model.TopupProduct, defaultCurrency string) {
	sort.SliceStable(products, func(i, j int) bool {
		left := kernel.FirstNonEmpty(products[i].Currency, model.PriceCurrencyCNY) == defaultCurrency
		right := kernel.FirstNonEmpty(products[j].Currency, model.PriceCurrencyCNY) == defaultCurrency
		return left && !right
	})
}

// DecorateProducts derives purchase availability and sale status used by both
// the storefront and the admin list.
func DecorateProducts(products []model.TopupProduct, now time.Time) []model.TopupProduct {
	for index := range products {
		product := &products[index]
		product.Kind = ProductKind(product.Kind)
		if product.SaleStrategy == "" {
			product.SaleStrategy = model.TopupSaleStrategyUnlimited
		}
		product.CanPurchase = product.Enabled
		product.SaleStatus = "on_sale"
		switch {
		case !product.Enabled:
			product.CanPurchase = false
			product.SaleStatus = "disabled"
		case product.SaleStrategy == model.TopupSaleStrategyInventory && product.StockRemaining <= 0:
			product.CanPurchase = false
			product.SaleStatus = "sold_out"
		case product.SaleStrategy == model.TopupSaleStrategyTimed:
			decorateTimedProduct(product, now)
		}
	}
	return products
}

func decorateTimedProduct(product *model.TopupProduct, now time.Time) {
	if product.SaleStartAt != nil && now.Before(*product.SaleStartAt) {
		product.CanPurchase = false
		product.SaleStatus = "upcoming"
		return
	}
	if product.SaleEndAt != nil && !now.Before(*product.SaleEndAt) {
		product.CanPurchase = false
		product.SaleStatus = "ended"
	}
}

// ProductFromRequest validates and normalizes an admin product document.
// Consumed stock is supplied by the caller after locking the product row.
func ProductFromRequest(id, actorID string, request ProductRequest, stock ProductStock) (*model.TopupProduct, error) {
	name := strings.TrimSpace(request.Name)
	if name == "" || len([]rune(name)) > 120 {
		return nil, kernel.BadAuthRequest("充值商品名称不能为空且不能超过 120 个字符")
	}
	currency, err := NormalizeCurrency(request.Currency)
	if err != nil {
		return nil, err
	}
	if err := validateProductAmount(request.AmountFen, currency); err != nil {
		return nil, err
	}
	kind, err := validateProductGrant(request)
	if err != nil {
		return nil, err
	}
	strategy, err := normalizeSaleStrategy(request)
	if err != nil {
		return nil, err
	}
	remaining, err := productStockRemaining(request, strategy, stock)
	if err != nil {
		return nil, err
	}
	return &model.TopupProduct{
		ID: id, Name: name, Description: kernel.TruncateRunes(strings.TrimSpace(request.Description), 500),
		Kind: kind, AmountFen: request.AmountFen, Currency: currency, CreditsMicrocredits: request.CreditsMicrocredits,
		StorageBytes: request.StorageBytes, StorageDurationDays: request.StorageDurationDays,
		Enabled: request.Enabled, SortOrder: request.SortOrder, SaleStrategy: strategy,
		PeriodDays: request.PeriodDays, PeriodPurchaseLimit: request.PeriodPurchaseLimit,
		StockTotal: request.StockTotal, StockRemaining: remaining,
		SaleStartAt: request.SaleStartAt, SaleEndAt: request.SaleEndAt,
		CreatedBy: actorID, UpdatedBy: actorID,
	}, nil
}

// AmountFen 是货币最小单位（分 / 美分），两种货币上限都是 100 万主单位。
func validateProductAmount(amountFen int64, currency string) error {
	if amountFen <= 0 || amountFen > 100_000_000 {
		return kernel.BadAuthRequest("充值金额必须为 0.01 至 1,000,000 " + currency)
	}
	return nil
}

func validateProductGrant(request ProductRequest) (model.TopupProductKind, error) {
	kind := ProductKind(request.Kind)
	if request.Kind != "" && request.Kind != model.TopupProductKindCredits && request.Kind != model.TopupProductKindStorage {
		return "", kernel.BadAuthRequest("商品类型无效")
	}
	if kind == model.TopupProductKindStorage {
		if request.CreditsMicrocredits != 0 {
			return "", kernel.BadAuthRequest("存储空间商品不能同时发放积分")
		}
		if err := storage.ValidStorageGrantSize(request.StorageBytes, request.StorageDurationDays); err != nil {
			return "", err
		}
		return kind, nil
	}
	if request.StorageBytes != 0 || request.StorageDurationDays != 0 {
		return "", kernel.BadAuthRequest("积分商品不能设置存储空间")
	}
	if request.CreditsMicrocredits <= 0 || request.CreditsMicrocredits > MaxCreditsMicrocredits {
		return "", kernel.BadAuthRequest("充值积分必须为 0.000001 至 10 亿积分")
	}
	return kind, nil
}

func normalizeSaleStrategy(request ProductRequest) (model.TopupSaleStrategy, error) {
	strategy := request.SaleStrategy
	if strategy == "" {
		strategy = model.TopupSaleStrategyUnlimited
	}
	switch strategy {
	case model.TopupSaleStrategyUnlimited:
	case model.TopupSaleStrategyPeriodic:
		if request.PeriodDays <= 0 || request.PeriodDays > 3650 || request.PeriodPurchaseLimit <= 0 || request.PeriodPurchaseLimit > 100000 {
			return "", kernel.BadAuthRequest("周期性商品需设置有效的周期天数和购买次数")
		}
	case model.TopupSaleStrategyInventory:
		if request.StockTotal <= 0 {
			return "", kernel.BadAuthRequest("库存性商品库存必须大于 0")
		}
	case model.TopupSaleStrategyTimed:
		if request.SaleStartAt == nil || request.SaleEndAt == nil || !request.SaleEndAt.After(*request.SaleStartAt) {
			return "", kernel.BadAuthRequest("限时商品必须设置有效的发售和结束时间")
		}
	default:
		return "", kernel.BadAuthRequest("上架策略无效")
	}
	return strategy, nil
}

func productStockRemaining(request ProductRequest, strategy model.TopupSaleStrategy, stock ProductStock) (int64, error) {
	if strategy != model.TopupSaleStrategyInventory {
		return 0, nil
	}
	consumed := stock.Consumed
	if consumed < 0 {
		consumed = 0
	}
	if request.StockTotal < consumed {
		return 0, kernel.BadAuthRequest(fmt.Sprintf("库存不能低于已售数量（至少 %d）", consumed))
	}
	return request.StockTotal - consumed, nil
}
