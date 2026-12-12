package bootstrap

import (
	"yingce/backend/internal/payment"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/plugincenter"
	pluginapp "yingce/backend/internal/plugincenter/application"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/pluginstore"
)

func newPluginApplication(repo *repository.Repository, svc *Host, runtime *plugincenter.Runtime) (*pluginapp.Service, error) {
	if repo == nil || svc == nil {
		return nil, pluginapp.ErrUnavailable
	}
	// Model and payment owners are installed after this composition step, so
	// their callbacks resolve through the Host instead of a frozen pointer.
	platformService := svc.Platform()
	return pluginapp.New(pluginapp.Dependencies{
		Runtime:      runtime,
		Store:        pluginstore.New(repo),
		RequireAdmin: svc.RequireAdmin,
		FeatureEnabled: func() (bool, error) {
			return platformService.FeatureEnabled(platform.FeatureSystemPlugins)
		},
		InvalidateCatalog: func() {
			if svc.ModelRuntime != nil {
				svc.ModelRuntime.InvalidateRouteCatalog()
			}
		},
		SetPaymentRegistry: func(r *payment.Registry) {
			if svc.PaymentApplication != nil {
				svc.PaymentApplication.SetRegistry(r)
			}
		},
		AppendAudit: svc.AppendAdminAuditRaw,
	})
}
