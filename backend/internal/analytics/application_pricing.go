package analytics

import (
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type ModelPricingRequest struct {
	ChannelID              string `json:"channelId"`
	Model                  string `json:"model"`
	Capability             string `json:"capability"`
	Currency               string `json:"currency"`
	InputPerMillionMicros  int64  `json:"inputPerMillionMicros"`
	OutputPerMillionMicros int64  `json:"outputPerMillionMicros"`
	CachedPerMillionMicros int64  `json:"cachedPerMillionMicros"`
	PerRequestMicros       int64  `json:"perRequestMicros"`
	PerMediaMicros         int64  `json:"perMediaMicros"`
	PerVideoSecondMicros   int64  `json:"perVideoSecondMicros"`
}

func (s *Application) AdminModelPricings(actor *model.User) ([]model.ModelPricing, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	return s.deps.Pricing.ModelPricings()
}

func (s *Application) SaveModelPricing(actor *model.User, id string, req ModelPricingRequest) (*model.ModelPricing, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	req.Model = strings.TrimSpace(req.Model)
	req.Capability = NormalizeCapability(req.Capability)
	req.Currency = strings.ToUpper(strings.TrimSpace(req.Currency))
	if req.Model == "" || req.Capability == "" {
		return nil, kernel.BadAuthRequest("请填写模型并选择能力类型")
	}
	if req.Currency == "" {
		req.Currency = "USD"
	}
	if len(req.Currency) > 12 || hasNegativePricing(req) {
		return nil, kernel.BadAuthRequest("价格配置格式无效")
	}
	pricing := &model.ModelPricing{ID: kernel.NewID(), CreatedAt: time.Now()}
	if id != "" {
		current, err := s.deps.Pricing.ModelPricingByID(id)
		if err != nil {
			return nil, err
		}
		if current == nil {
			return nil, ErrUnavailable
		}
		pricing = current
	}
	pricing.ChannelID = strings.TrimSpace(req.ChannelID)
	pricing.Model = req.Model
	pricing.Capability = req.Capability
	pricing.Currency = req.Currency
	pricing.InputPerMillionMicros = req.InputPerMillionMicros
	pricing.OutputPerMillionMicros = req.OutputPerMillionMicros
	pricing.CachedPerMillionMicros = req.CachedPerMillionMicros
	pricing.PerRequestMicros = req.PerRequestMicros
	pricing.PerMediaMicros = req.PerMediaMicros
	pricing.PerVideoSecondMicros = req.PerVideoSecondMicros
	pricing.UpdatedAt = time.Now()
	if err := s.deps.Pricing.SaveModelPricing(pricing); err != nil {
		return nil, err
	}
	return pricing, nil
}

func (s *Application) DeleteModelPricing(actor *model.User, id string) error {
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	return s.deps.Pricing.DeleteModelPricing(id)
}

func hasNegativePricing(req ModelPricingRequest) bool {
	return req.InputPerMillionMicros < 0 || req.OutputPerMillionMicros < 0 || req.CachedPerMillionMicros < 0 || req.PerRequestMicros < 0 || req.PerMediaMicros < 0 || req.PerVideoSecondMicros < 0
}
