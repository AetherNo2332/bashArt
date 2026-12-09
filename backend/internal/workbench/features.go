package workbench

import "yingce/backend/internal/kernel"

type FeatureGate interface {
	RequireWorkbenchFeature(kind string) error
}

type FeatureGateFunc func(kind string) error

func (f FeatureGateFunc) RequireWorkbenchFeature(kind string) error { return f(kind) }

func (s *Service) requireCatalogFeature(kind string) error {
	if s.features == nil {
		return kernel.NewAppError(503, "工作台功能开关未配置")
	}
	return s.features.RequireWorkbenchFeature(kind)
}
