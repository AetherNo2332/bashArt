package main

import (
	"context"
	"encoding/json"
	"testing"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/repository"
)

// Use the production cmd adapter so integration tests exercise the original
// repository transactions instead of recreating app's removed private wiring.
func newPaymentTestRuntime(t *testing.T, repo *repository.Repository) *payment.AppService {
	t.Helper()
	app, err := newPaymentRuntime(repo, payment.AppDeps{
		RequireAdmin: func(actor *model.User) error {
			if actor == nil {
				return kernel.Unauthorized("请先登录")
			}
			if actor.Role != model.UserRoleAdmin {
				return kernel.Forbidden("需要管理员权限")
			}
			return nil
		},
		AppendAudit:         func(*model.User, payment.AuditRecord) error { return nil },
		CreditsEnabled:      func() (bool, error) { return true, nil },
		RequireCredits:      func() error { return nil },
		Encrypt:             func(value string) (string, error) { return value, nil },
		Decrypt:             func(value string) (string, error) { return value, nil },
		PluginState:         func(string) (bool, error) { return true, nil },
		PluginManifest:      func(string) (json.RawMessage, bool) { return nil, false },
		AfterStorageGranted: func(*model.PaymentOrder) {},
		ReferralCommission:  func(*model.PaymentOrder) {},
		StartWorker:         func(func(context.Context)) bool { t.Fatal("test unexpectedly started a worker"); return false },
	})
	if err != nil {
		t.Fatal(err)
	}
	return app
}
