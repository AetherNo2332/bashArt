package payment

import (
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const maxTopupCreditsMicrocredits = MaxCreditsMicrocredits

type TopupProductRequest = ProductRequest

func (s *AppService) TopupProducts(actor *model.User) ([]model.TopupProduct, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	creditsEnabled, err := s.deps.CreditsEnabled()
	if err != nil {
		return nil, err
	}
	products, err := s.store.TopupProducts(false)
	if err != nil {
		return nil, err
	}
	// 积分功能关闭时只隐藏积分商品，存储空间商品照常售卖。
	visible := make([]model.TopupProduct, 0, len(products))
	for _, product := range products {
		if ProductKind(product.Kind) == model.TopupProductKindCredits && !creditsEnabled {
			continue
		}
		visible = append(visible, product)
	}
	settings, err := s.paymentSettings()
	if err != nil {
		return nil, err
	}
	SortProductsByCurrency(visible, settings.DefaultCurrency)
	return DecorateProducts(visible, time.Now()), nil
}

func (s *AppService) AdminTopupProducts(actor *model.User) ([]model.TopupProduct, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	products, err := s.store.TopupProducts(true)
	if err != nil {
		return nil, err
	}
	return DecorateProducts(products, time.Now()), nil
}

func (s *AppService) CreateTopupProduct(actor *model.User, request TopupProductRequest) (*model.TopupProduct, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if strings.TrimSpace(request.Currency) == "" {
		settings, settingsErr := s.paymentSettings()
		if settingsErr != nil {
			return nil, settingsErr
		}
		request.Currency = settings.DefaultCurrency
	}
	product, err := topupProductFromRequest(kernel.NewID(), actor.ID, request, 0, 0)
	if err != nil {
		return nil, err
	}
	if err := s.store.CreateTopupProduct(product); err != nil {
		return nil, err
	}
	if err := s.appendAdminAudit(actor, "topup_product.create", "topup_product", product.ID, "创建充值商品", map[string]any{"kind": product.Kind, "amountFen": product.AmountFen, "currency": product.Currency, "creditsMicrocredits": product.CreditsMicrocredits, "storageBytes": product.StorageBytes, "storageDurationDays": product.StorageDurationDays, "saleStrategy": product.SaleStrategy}); err != nil {
		return nil, err
	}
	return product, nil
}

func (s *AppService) UpdateTopupProduct(actor *model.User, id string, request TopupProductRequest) (*model.TopupProduct, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	var product *model.TopupProduct
	// 已售数量必须在锁住商品行之后计算，否则会覆盖并发下单扣减或关单退回的库存。
	err := s.store.UpdateTopupProduct(id, func(existing *model.TopupProduct) (*model.TopupProduct, error) {
		// 类型决定发放的权益，已上架商品不允许改类型，避免历史订单与后台列表含义错位。
		if ProductKind(request.Kind) != ProductKind(existing.Kind) {
			return nil, kernel.BadAuthRequest("商品类型创建后不能修改，请新建商品")
		}
		if strings.TrimSpace(request.Currency) == "" {
			request.Currency = firstNonEmptyString(existing.Currency, model.PriceCurrencyCNY)
		}
		consumed := existing.StockTotal - existing.StockRemaining
		if existing.SaleStrategy != model.TopupSaleStrategyInventory {
			consumed = 0
		}
		built, buildErr := topupProductFromRequest(id, actor.ID, request, existing.StockTotal, consumed)
		if buildErr != nil {
			return nil, buildErr
		}
		product = built
		return built, nil
	})
	if err != nil {
		return nil, err
	}
	if err := s.appendAdminAudit(actor, "topup_product.update", "topup_product", product.ID, "更新充值商品", map[string]any{"kind": product.Kind, "enabled": product.Enabled, "saleStrategy": product.SaleStrategy}); err != nil {
		return nil, err
	}
	return s.store.TopupProduct(product.ID)
}

func topupProductFromRequest(id, actorID string, request TopupProductRequest, stockArgs ...int64) (*model.TopupProduct, error) {
	stock := ProductStock{}
	if len(stockArgs) > 1 {
		stock.Consumed = stockArgs[1]
	}
	return ProductFromRequest(id, actorID, request, stock)
}
