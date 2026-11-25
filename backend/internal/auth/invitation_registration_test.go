package auth

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestPublicAuthSettingsReportsInvitationPolicy(t *testing.T) {
	svc, db := newRegistrationTestService(t)
	t.Setenv("CANVAS_INVITATION_REQUIRED", "true")
	check := func(want bool) {
		t.Helper()
		settings, err := svc.PublicAuthSettings()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(settings)
		if err != nil {
			t.Fatal(err)
		}
		var response map[string]any
		if err := json.Unmarshal(raw, &response); err != nil {
			t.Fatal(err)
		}
		if got := response["invitationRequired"]; got != want {
			t.Fatalf("invitationRequired = %v, want %t", got, want)
		}
	}

	check(false)
	if err := db.Create(&model.User{ID: "admin-invite-policy", Username: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	check(true)
	t.Setenv("CANVAS_INVITATION_REQUIRED", "false")
	check(false)
}

// 邀请码闭环：注册时校验、扣用量、把邀请码上的计费档位落到用户身上。
func TestRegisterWithInvitationAppliesTierAndConsumesUse(t *testing.T) {
	base, db := newRegistrationTestService(t)
	// 换成带密钥的 Host：邀请码摘要走 verificationHash，缺密钥会直接 503。
	svc := New(base.repo, invitationTestHost{}, nil)
	// 需要邀请码的站点：注册网关开启，且已存在用户（首个管理员不走邀请码）。
	if err := db.Create(&model.User{ID: "admin-1", Username: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.SystemSetting{Key: registrationSettingKey, ValueJSON: `{"enabled":true,"emailVerificationRequired":false}`}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Invitation{}, &model.InvitationUse{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CANVAS_INVITATION_REQUIRED", "true")

	inviteSvc := New(svc.repo, invitationTestHost{}, nil)
	code := testInvitationCode()
	invite := seedInvitation(t, db, inviteSvc, code, model.UserPricingTierSpecialInvited, 2, time.Hour)

	// 不带邀请码必须被拒，且报的是统一文案（不区分「没填」和「填错」）。
	_, err := svc.Register(RegisterRequest{Username: "no-code", Password: "password-1", AcceptedTerms: true})
	if err == nil {
		t.Fatal("registration without an invitation code was accepted")
	}
	if !strings.Contains(err.Error(), "邀请码无效") {
		t.Fatalf("missing-code error = %v, want the generic invalid-invitation message", err)
	}
	var created int64
	if err := db.Model(&model.User{}).Where("username = ?", "no-code").Count(&created).Error; err != nil {
		t.Fatal(err)
	}
	if created != 0 {
		t.Fatal("rejected registration still created a user")
	}

	// 带有效邀请码可以注册，并且拿到特别邀请档位。
	result, err := svc.Register(RegisterRequest{
		Username: "invited-user", Password: "password-1", AcceptedTerms: true, InviteCode: code,
	})
	if err != nil {
		t.Fatalf("Register with invitation: %v", err)
	}
	if result == nil || result.User.PricingTier != model.UserPricingTierSpecialInvited {
		t.Fatalf("registered user = %+v, want special-invited tier", result)
	}

	var after model.Invitation
	if err := db.First(&after, "id = ?", invite.ID).Error; err != nil {
		t.Fatal(err)
	}
	if after.UsedCount != 1 {
		t.Fatalf("used count = %d, want 1", after.UsedCount)
	}
	var uses int64
	if err := db.Model(&model.InvitationUse{}).Where("invitation_id = ?", invite.ID).Count(&uses).Error; err != nil {
		t.Fatal(err)
	}
	if uses != 1 {
		t.Fatalf("invitation uses = %d, want 1", uses)
	}
}
