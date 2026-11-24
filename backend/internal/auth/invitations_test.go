package auth

import (
	"errors"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newInvitationTestService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+kernel.NewID()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.Invitation{}, &model.InvitationUse{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	return New(repository.New(db), invitationTestHost{}, nil), db
}

// invitationTestHost 提供稳定密钥，让邀请码摘要可复现；其余能力用 nopHost 的空实现。
type invitationTestHost struct {
	nopHost
}

func (invitationTestHost) SettingsEncryptionKey() ([]byte, error) {
	return []byte("0123456789abcdef0123456789abcdef"), nil
}

func (invitationTestHost) RequireAdmin(*model.User) error { return nil }

func seedInvitation(t *testing.T, db *gorm.DB, svc *Service, code string, tier string, maxUses int, expiresIn time.Duration) model.Invitation {
	t.Helper()
	hash, err := svc.verificationHash("studio-invitation:" + code)
	if err != nil {
		t.Fatalf("hash invitation: %v", err)
	}
	invite := model.Invitation{
		ID:          kernel.NewID(),
		CodeHash:    hash,
		Label:       "测试邀请码",
		PricingTier: tier,
		MaxUses:     maxUses,
		ExpiresAt:   time.Now().Add(expiresIn),
		CreatedBy:   "admin-1",
		CreatedAt:   time.Now(),
	}
	if err := db.Create(&invite).Error; err != nil {
		t.Fatalf("seed invitation: %v", err)
	}
	return invite
}

func testInvitationCode() string {
	return "ST-" + strings.Repeat("A", 48)
}

func TestRegistrationInvitationValidatesShapeAndState(t *testing.T) {
	svc, db := newInvitationTestService(t)
	t.Setenv("CANVAS_INVITATION_REQUIRED", "true")

	// 形状不对：不是 ST- 前缀、长度不对，都报同一句「邀请码无效」。
	for _, code := range []string{"", "ST-short", strings.Repeat("B", 51), "XX-" + strings.Repeat("A", 48)} {
		_, err := svc.registrationInvitation(code)
		if err == nil {
			t.Fatalf("code %q was accepted", code)
		}
		if !strings.Contains(err.Error(), "邀请码无效") {
			t.Fatalf("code %q error = %v, want an invalid-invitation message", code, err)
		}
	}

	valid := testInvitationCode()
	seedInvitation(t, db, svc, valid, model.UserPricingTierSpecialInvited, 1, time.Hour)
	hash, err := svc.registrationInvitation(strings.ToLower(valid))
	if err != nil {
		t.Fatalf("valid invitation rejected: %v", err)
	}
	if hash == "" {
		t.Fatal("hash is empty")
	}
	// 大小写不敏感，同一码得到同一摘要。
	again, err := svc.registrationInvitation(valid)
	if err != nil || again != hash {
		t.Fatalf("case-insensitive hash mismatch: %q vs %q (%v)", again, hash, err)
	}
}

func TestRegistrationInvitationRejectsExpiredAndRevoked(t *testing.T) {
	svc, db := newInvitationTestService(t)
	t.Setenv("CANVAS_INVITATION_REQUIRED", "true")

	expired := testInvitationCode()
	seedInvitation(t, db, svc, expired, model.UserPricingTierStandard, 5, -time.Hour)
	if _, err := svc.registrationInvitation(expired); err == nil {
		t.Fatal("expired invitation was accepted")
	}

	revoked := "ST-" + strings.Repeat("C", 48)
	invite := seedInvitation(t, db, svc, revoked, model.UserPricingTierStandard, 5, time.Hour)
	admin := &model.User{ID: "admin-1", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	if err := svc.RevokeInvitation(admin, invite.ID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := svc.registrationInvitation(revoked); err == nil {
		t.Fatal("revoked invitation was accepted")
	}
}

func TestRegistrationInvitationOptionalWhenNotRequired(t *testing.T) {
	svc, _ := newInvitationTestService(t)
	t.Setenv("CANVAS_INVITATION_REQUIRED", "false")
	hash, err := svc.registrationInvitation("")
	if err != nil || hash != "" {
		t.Fatalf("optional invitation = (%q, %v), want empty", hash, err)
	}
	// 不强制时填了坏码仍然要校验。
	if _, err := svc.registrationInvitation("bogus"); err == nil {
		t.Fatal("invalid code accepted while invitation was optional but provided")
	}
}

func TestCreateInvitationStoresHashAndAudits(t *testing.T) {
	svc, db := newInvitationTestService(t)
	admin := &model.User{ID: "admin-1", Role: model.UserRoleAdmin, Status: model.UserStatusActive}

	created, err := svc.CreateInvitation(admin, CreateInvitationRequest{
		Label: "渠道 A", PricingTier: model.UserPricingTierSpecialInvited, MaxUses: 3, ExpiresInDays: 7,
	})
	if err != nil {
		t.Fatalf("CreateInvitation: %v", err)
	}
	if !strings.HasPrefix(created.Code, "ST-") || len(created.Code) != 51 {
		t.Fatalf("code = %q", created.Code)
	}
	// 只存摘要：库里不能出现原文。
	var stored model.Invitation
	if err := db.First(&stored, "id = ?", created.Invitation.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.CodeHash == created.Code || strings.Contains(stored.CodeHash, created.Code) {
		t.Fatal("invitation code stored in plaintext")
	}
	if stored.PricingTier != model.UserPricingTierSpecialInvited || stored.MaxUses != 3 {
		t.Fatalf("stored = %+v", stored)
	}
	var events int64
	if err := db.Model(&model.AdminAuditEvent{}).Where("action = ?", "invitation.create").Count(&events).Error; err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("audit events = %d, want 1", events)
	}
}

func TestCreateInvitationRejectsInvalidInput(t *testing.T) {
	svc, _ := newInvitationTestService(t)
	admin := &model.User{ID: "admin-1", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	cases := []CreateInvitationRequest{
		{Label: "", MaxUses: 1, ExpiresInDays: 1},
		{Label: "x", MaxUses: 0, ExpiresInDays: 1},
		{Label: "x", MaxUses: 1001, ExpiresInDays: 1},
		{Label: "x", MaxUses: 1, ExpiresInDays: 0},
		{Label: "x", MaxUses: 1, ExpiresInDays: 366},
		{Label: "x", PricingTier: "vip", MaxUses: 1, ExpiresInDays: 1},
	}
	for _, req := range cases {
		if _, err := svc.CreateInvitation(admin, req); err == nil {
			t.Fatalf("invalid request accepted: %+v", req)
		}
	}
	// 非管理员一律拒绝。
	user := &model.User{ID: "user-1", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if _, err := svc.CreateInvitation(user, CreateInvitationRequest{Label: "x", MaxUses: 1, ExpiresInDays: 1}); err == nil {
		t.Fatal("non-admin created an invitation")
	}
}

func TestCreateInvitedUserConsumesUseAndAppliesTier(t *testing.T) {
	svc, db := newInvitationTestService(t)
	code := testInvitationCode()
	invite := seedInvitation(t, db, svc, code, model.UserPricingTierSpecialInvited, 1, time.Hour)
	hash, err := svc.verificationHash("studio-invitation:" + code)
	if err != nil {
		t.Fatal(err)
	}

	user := &model.User{ID: "user-1", Username: "creator", DisplayName: "Creator", Role: model.UserRoleUser, Status: model.UserStatusActive, PricingTier: model.UserPricingTierStandard}
	if err := svc.repo.CreateInvitedUser(user, hash, "", ""); err != nil {
		t.Fatalf("CreateInvitedUser: %v", err)
	}
	// 邀请码上的档位覆盖用户自带值。
	if user.PricingTier != model.UserPricingTierSpecialInvited {
		t.Fatalf("pricing tier = %q", user.PricingTier)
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
		t.Fatalf("uses = %d, want 1", uses)
	}
	// 用完后再兑换必须失败，且不产生第二个用户。
	second := &model.User{ID: "user-2", Username: "other", Role: model.UserRoleUser, Status: model.UserStatusActive}
	err = svc.repo.CreateInvitedUser(second, hash, "", "")
	if !errors.Is(err, repository.ErrInvitationInvalid) {
		t.Fatalf("exhausted invitation error = %v", err)
	}
	var users int64
	if err := db.Model(&model.User{}).Count(&users).Error; err != nil {
		t.Fatal(err)
	}
	if users != 1 {
		t.Fatalf("users = %d, want 1 (failed redemption must not create a user)", users)
	}
}
