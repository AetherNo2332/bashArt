package app

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newMembershipTestService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+newID()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&model.User{}, &model.MembershipGrant{}, &model.MembershipContent{}, &model.AdminAuditEvent{},
	); err != nil {
		t.Fatal(err)
	}
	admin := model.User{ID: "admin-1", Username: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	member := model.User{ID: "user-1", Username: "member", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	return &Service{repo: repository.New(db)}, db
}

func memberUser() *model.User {
	return &model.User{ID: "user-1", Username: "member", Role: model.UserRoleUser, Status: model.UserStatusActive}
}

func TestMembershipFreeWhenNoActiveGrant(t *testing.T) {
	svc, db := newMembershipTestService(t)
	now := time.Now()
	// 过期与未开始都不算数。
	grants := []model.MembershipGrant{
		{ID: "g1", UserID: "user-1", PaymentOrderID: "order-1", Tier: "pro", StartsAt: now.Add(-48 * time.Hour), ExpiresAt: now.Add(-time.Hour)},
		{ID: "g2", UserID: "user-1", PaymentOrderID: "order-2", Tier: "creator", StartsAt: now.Add(24 * time.Hour), ExpiresAt: now.Add(72 * time.Hour)},
	}
	if err := db.Create(&grants).Error; err != nil {
		t.Fatal(err)
	}
	status, err := svc.Membership(memberUser())
	if err != nil {
		t.Fatal(err)
	}
	if status.Tier != "free" || status.ExpiresAt != nil {
		t.Fatalf("status = %+v, want free with no expiry", status)
	}
}

func TestMembershipTakesHighestActiveTier(t *testing.T) {
	svc, db := newMembershipTestService(t)
	now := time.Now()
	creatorExpiry := now.Add(48 * time.Hour)
	proExpiry := now.Add(24 * time.Hour)
	grants := []model.MembershipGrant{
		{ID: "g1", UserID: "user-1", PaymentOrderID: "order-1", Tier: "creator", StartsAt: now.Add(-time.Hour), ExpiresAt: creatorExpiry},
		{ID: "g2", UserID: "user-1", PaymentOrderID: "order-2", Tier: "pro", StartsAt: now.Add(-time.Hour), ExpiresAt: proExpiry},
	}
	if err := db.Create(&grants).Error; err != nil {
		t.Fatal(err)
	}
	status, err := svc.Membership(memberUser())
	if err != nil {
		t.Fatal(err)
	}
	// pro 等级更高，即使 creator 到期更晚也应显示 pro。
	if status.Tier != "pro" || status.ExpiresAt == nil {
		t.Fatalf("status = %+v, want pro", status)
	}
	if diff := status.ExpiresAt.Sub(proExpiry); diff > time.Second || diff < -time.Second {
		t.Fatalf("expiresAt = %v, want ~%v", status.ExpiresAt, proExpiry)
	}
}

func TestMembershipMergesContiguousRenewals(t *testing.T) {
	svc, db := newMembershipTestService(t)
	now := time.Now()
	first := now.Add(24 * time.Hour)
	second := now.Add(48 * time.Hour)
	third := now.Add(72 * time.Hour)
	// 三段首尾相接的 pro 续期，应当合并成最晚的到期时间。
	grants := []model.MembershipGrant{
		{ID: "g1", UserID: "user-1", PaymentOrderID: "order-1", Tier: "pro", StartsAt: now.Add(-time.Hour), ExpiresAt: first},
		{ID: "g2", UserID: "user-1", PaymentOrderID: "order-2", Tier: "pro", StartsAt: first, ExpiresAt: second},
		{ID: "g3", UserID: "user-1", PaymentOrderID: "order-3", Tier: "pro", StartsAt: second, ExpiresAt: third},
	}
	if err := db.Create(&grants).Error; err != nil {
		t.Fatal(err)
	}
	status, err := svc.Membership(memberUser())
	if err != nil {
		t.Fatal(err)
	}
	if status.ExpiresAt == nil {
		t.Fatal("expiresAt is nil")
	}
	if diff := status.ExpiresAt.Sub(third); diff > time.Second || diff < -time.Second {
		t.Fatalf("expiresAt = %v, want merged ~%v", status.ExpiresAt, third)
	}
}

func TestMembershipContentGateEnforcesTierAndEnabled(t *testing.T) {
	svc, db := newMembershipTestService(t)
	rows := []model.MembershipContent{
		{ID: "c1", Title: "创作者手册", Tier: "creator", Body: "正文", Enabled: true, CreatedBy: "admin-1"},
		{ID: "c2", Title: "专业版手册", Tier: "pro", Body: "专业正文", Enabled: true, CreatedBy: "admin-1"},
		{ID: "c3", Title: "草稿", Tier: "creator", Body: "未发布", Enabled: false, CreatedBy: "admin-1"},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := db.Create(&model.MembershipGrant{
		ID: "g1", UserID: "user-1", PaymentOrderID: "order-1", Tier: "creator", StartsAt: now.Add(-time.Hour), ExpiresAt: now.Add(24 * time.Hour),
	}).Error; err != nil {
		t.Fatal(err)
	}

	// creator 能读 creator 内容。
	if view, err := svc.MembershipContent(memberUser(), "c1"); err != nil || view.Content != "正文" {
		t.Fatalf("creator content = %+v, err = %v", view, err)
	}
	// 但读不了 pro 内容。
	if _, err := svc.MembershipContent(memberUser(), "c2"); err == nil {
		t.Fatal("creator 读到了 pro 内容")
	}
	// 未启用内容对普通用户是 404，不是 403——不暴露草稿存在。
	if _, err := svc.MembershipContent(memberUser(), "c3"); err == nil {
		t.Fatal("未启用内容被读到")
	}
	// 管理员不受等级限制，但目录仍不带正文。
	if view, err := svc.MembershipContent(adminUser(), "c2"); err != nil || view.Content != "专业正文" {
		t.Fatalf("admin read = %+v, err = %v", view, err)
	}
	list, err := svc.MembershipContents(adminUser(), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range list {
		if row.Body != "" {
			t.Fatalf("目录泄露了正文：%+v", row)
		}
	}
	// 普通用户目录只看得到已启用的两条。
	public, err := svc.MembershipContents(memberUser(), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(public) != 2 {
		t.Fatalf("public contents = %d, want 2", len(public))
	}
}

func TestSaveMembershipContentValidatesAndAudits(t *testing.T) {
	svc, db := newMembershipTestService(t)
	created, err := svc.SaveMembershipContent(adminUser(), "", MembershipContentRequest{
		Title: "创作者手册", Summary: "简介", Tier: "creator", Content: "正文", Enabled: true,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID == "" {
		t.Fatal("id is empty")
	}
	var events int64
	if err := db.Model(&model.AdminAuditEvent{}).Where("action = ?", "membership.content.save").Count(&events).Error; err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("audit events = %d, want 1", events)
	}

	// 等级必须是 creator 或 pro。
	if _, err := svc.SaveMembershipContent(adminUser(), "", MembershipContentRequest{
		Title: "无效等级", Tier: "vip", Content: "正文",
	}); err == nil {
		t.Fatal("无效等级被接受")
	}
	// 正文不能为空。
	if _, err := svc.SaveMembershipContent(adminUser(), "", MembershipContentRequest{
		Title: "空正文", Tier: "pro", Content: "   ",
	}); err == nil {
		t.Fatal("空正文被接受")
	}
	// 更新不存在的记录是 404。
	if _, err := svc.SaveMembershipContent(adminUser(), "missing", MembershipContentRequest{
		Title: "更新", Tier: "pro", Content: "正文",
	}); err == nil {
		t.Fatal("更新不存在的记录被接受")
	}
	// 非管理员不能保存。
	if _, err := svc.SaveMembershipContent(memberUser(), "", MembershipContentRequest{
		Title: "越权", Tier: "pro", Content: "正文",
	}); err == nil {
		t.Fatal("非管理员保存了内容")
	}
}
