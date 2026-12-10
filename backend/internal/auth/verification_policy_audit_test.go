package auth

import (
	"testing"

	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
)

type verificationPolicyAdminHost struct{ nopHost }

func (verificationPolicyAdminHost) RequireAdmin(actor *model.User) error {
	return channeladmin.RequireAdmin(actor)
}

func TestVerificationPolicyUpdateWritesAdminAudit(t *testing.T) {
	svc, db := newPasswordResetTestService(t)
	svc.host = verificationPolicyAdminHost{}
	if err := db.AutoMigrate(&model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	actor := &model.User{ID: "policy-admin", Role: model.UserRoleAdmin}
	policy := VerificationPolicy{EmailLogin: true}
	result, err := svc.UpdateVerificationPolicy(actor, policy)
	if err != nil || result == nil || *result != policy {
		t.Fatalf("update result = %+v, error = %v", result, err)
	}
	var event model.AdminAuditEvent
	if err := db.First(&event).Error; err != nil {
		t.Fatal(err)
	}
	if event.ActorUserID != actor.ID || event.Action != "auth.policy.update" || event.TargetType != "setting" || event.TargetID != authPolicyKey || event.Summary != "更新验证码登录注册策略" || event.MetadataJSON != "" {
		t.Fatalf("policy audit = %+v", event)
	}
}

func TestVerificationPolicyUpdateReturnsAuditFailure(t *testing.T) {
	svc, _ := newPasswordResetTestService(t)
	svc.host = verificationPolicyAdminHost{}
	actor := &model.User{ID: "policy-admin", Role: model.UserRoleAdmin}
	if result, err := svc.UpdateVerificationPolicy(actor, VerificationPolicy{}); err == nil || result != nil {
		t.Fatalf("missing audit table must fail the update response, result = %+v, error = %v", result, err)
	}
}

func TestVerificationPolicyUpdateRejectsNonAdminBeforeWrite(t *testing.T) {
	for _, actor := range []*model.User{nil, {ID: "ordinary-user", Role: model.UserRoleUser}} {
		svc, db := newPasswordResetTestService(t)
		svc.host = verificationPolicyAdminHost{}
		if _, err := svc.UpdateVerificationPolicy(actor, VerificationPolicy{}); err == nil {
			t.Fatal("non-admin policy update was accepted")
		}
		var count int64
		if err := db.Model(&model.SystemSetting{}).Where("key = ?", authPolicyKey).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("unauthorized policy writes = %d, error = %v", count, err)
		}
	}
}
