package app

import (
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newModerationTestService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+newID()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&model.User{}, &model.Resource{}, &model.SystemSetting{},
		&model.ModerationCase{}, &model.ModerationEvent{}, &model.AdminAuditEvent{},
	); err != nil {
		t.Fatal(err)
	}
	admin := model.User{ID: "admin-1", Username: "moderator", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	reporter := model.User{ID: "user-1", Username: "reporter", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&reporter).Error; err != nil {
		t.Fatal(err)
	}
	return &Service{repo: repository.New(db)}, db
}

func adminUser() *model.User {
	return &model.User{ID: "admin-1", Username: "moderator", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
}

func reporterUser() *model.User {
	return &model.User{ID: "user-1", Username: "reporter", Role: model.UserRoleUser, Status: model.UserStatusActive}
}

func TestSubmitModerationReportValidatesInput(t *testing.T) {
	svc, _ := newModerationTestService(t)
	valid := ModerationReportRequest{Category: "fraud", Description: "这里有欺诈内容", Location: "任务 1"}
	if _, err := svc.SubmitModerationReport(reporterUser(), valid); err != nil {
		t.Fatalf("valid report rejected: %v", err)
	}
	for name, req := range map[string]ModerationReportRequest{
		"未知类别": {Category: "nope", Description: "这里有欺诈内容", Location: "x"},
		"说明过短": {Category: "fraud", Description: "短", Location: "x"},
		"缺少位置": {Category: "fraud", Description: "这里有欺诈内容"},
		"证据过多": {Category: "fraud", Description: "这里有欺诈内容", Location: "x", EvidenceIDs: []string{"1", "2", "3", "4", "5", "6", "7"}},
	} {
		if _, err := svc.SubmitModerationReport(reporterUser(), req); err == nil {
			t.Fatalf("%s 被接受", name)
		}
	}
	// 未登录不能举报。
	if _, err := svc.SubmitModerationReport(nil, valid); err == nil {
		t.Fatal("匿名举报被接受")
	}
}

func TestModerationDailyLimitBlocksTwentyFirstReport(t *testing.T) {
	svc, _ := newModerationTestService(t)
	for index := 0; index < 20; index++ {
		_, err := svc.SubmitModerationReport(reporterUser(), ModerationReportRequest{
			Category: "other", Description: "这是第若干次举报内容", Location: "位置",
		})
		if err != nil {
			t.Fatalf("report %d rejected: %v", index+1, err)
		}
	}
	_, err := svc.SubmitModerationReport(reporterUser(), ModerationReportRequest{
		Category: "other", Description: "这是第二十一次举报内容", Location: "位置",
	})
	if err == nil {
		t.Fatal("第 21 次举报被接受")
	}
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr.Status != 429 {
		t.Fatalf("error = %v, want 429 rate limited", err)
	}
}

func TestUserModerationListHidesEvidenceAndReporter(t *testing.T) {
	svc, db := newModerationTestService(t)
	resource := model.Resource{ID: "res-1", UserID: "user-1", Kind: "image", MimeType: "image/png", Size: 1024, Status: model.ResourceStatusReady}
	if err := db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SubmitModerationReport(reporterUser(), ModerationReportRequest{
		Category: "fraud", Description: "这里有欺诈内容", Location: "位置", ResourceID: "res-1",
	}); err != nil {
		t.Fatal(err)
	}

	page, err := svc.ListModerationCases(reporterUser(), false, "", 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("items = %d", len(page.Items))
	}
	item := page.Items[0]
	if item.EvidenceJSON != "" || item.ResourceSnapshot != "" || item.ReporterID != "" {
		t.Fatalf("用户列表泄露了审核内部字段：%+v", item)
	}
	// 管理员能看到完整记录。
	adminPage, err := svc.ListModerationCases(adminUser(), true, "", 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if adminPage.Items[0].ResourceSnapshot == "" || adminPage.Items[0].ReporterID == "" {
		t.Fatal("管理员列表丢了内部字段")
	}
}

func TestModerationQuarantineBlocksResourceAndReleaseClears(t *testing.T) {
	svc, db := newModerationTestService(t)
	resource := model.Resource{ID: "res-1", UserID: "user-1", Kind: "image", MimeType: "image/png", Size: 1024, Status: model.ResourceStatusReady}
	if err := db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	row, err := svc.SubmitModerationReport(reporterUser(), ModerationReportRequest{
		Category: "sexual", Description: "这里有违规内容", Location: "位置", ResourceID: "res-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	detail, err := svc.ActOnModeration(adminUser(), row.ID, ModerationActionRequest{
		Version: row.Version, Action: "quarantine", Note: "确认需要隔离",
	})
	if err != nil {
		t.Fatalf("quarantine: %v", err)
	}
	if !detail.Case.Quarantined || !detail.Blocked {
		t.Fatalf("detail = %+v, want quarantined and blocked", detail)
	}
	// 隔离后资源受删除保护。
	if err := svc.repo.RequireNoModerationHolds([]string{"res-1"}); err == nil {
		t.Fatal("隔离资源仍可删除")
	}

	detail, err = svc.ActOnModeration(adminUser(), row.ID, ModerationActionRequest{
		Version: detail.Case.Version, Action: "release", Note: "复核后放行",
	})
	if err != nil {
		t.Fatalf("release: %v", err)
	}
	if detail.Case.Quarantined || detail.Blocked {
		t.Fatalf("detail = %+v, want released", detail)
	}
}

func TestModerationActionRequiresFreshVersionAndReplyOnClose(t *testing.T) {
	svc, _ := newModerationTestService(t)
	row, err := svc.SubmitModerationReport(reporterUser(), ModerationReportRequest{
		Category: "other", Description: "这里有可疑内容", Location: "位置",
	})
	if err != nil {
		t.Fatal(err)
	}
	// 结案必须给举报人回复。
	if _, err := svc.ActOnModeration(adminUser(), row.ID, ModerationActionRequest{
		Version: row.Version, Action: "resolve", Note: "处理完成",
	}); err == nil {
		t.Fatal("缺少回复的结案被接受")
	}
	// 版本过期要 409。
	if _, err := svc.ActOnModeration(adminUser(), row.ID, ModerationActionRequest{
		Version: row.Version + 99, Action: "note", Note: "补充说明",
	}); err == nil || !strings.Contains(err.Error(), "刷新") {
		t.Fatalf("stale version error = %v", err)
	}
	// 未知动作拒绝。
	if _, err := svc.ActOnModeration(adminUser(), row.ID, ModerationActionRequest{
		Version: row.Version, Action: "explode", Note: "非法动作",
	}); err == nil {
		t.Fatal("未知动作被接受")
	}
}

func TestModerationPatrolAndSettings(t *testing.T) {
	svc, _ := newModerationTestService(t)
	if err := svc.RecordModerationPatrol(adminUser(), "巡视首页与素材库，未发现违规"); err != nil {
		t.Fatalf("patrol: %v", err)
	}
	if err := svc.RecordModerationPatrol(adminUser(), "太短"); err == nil {
		t.Fatal("过短的巡查记录被接受")
	}
	patrols, err := svc.AdminModerationPatrols(adminUser())
	if err != nil || len(patrols) != 1 {
		t.Fatalf("patrols = %d, err = %v", len(patrols), err)
	}

	saved, err := svc.SaveModerationSettings(adminUser(), ModerationSettings{
		ReportEmail: "report@example.com", ReportPhone: "010-0000", ResponsiblePerson: "负责人", PatrolIntervalHours: 24,
	})
	if err != nil {
		t.Fatalf("save settings: %v", err)
	}
	if saved.ReportEmail != "report@example.com" {
		t.Fatalf("settings = %+v", saved)
	}
	// 公开接口只暴露邮箱与电话。
	public, err := svc.PublicModerationContact()
	if err != nil {
		t.Fatal(err)
	}
	if len(public) != 2 || public["reportEmail"] != "report@example.com" {
		t.Fatalf("public contact = %v", public)
	}
	// 非法邮箱与越界巡查间隔都要拒绝。
	if _, err := svc.SaveModerationSettings(adminUser(), ModerationSettings{ReportEmail: "not-an-email", PatrolIntervalHours: 24}); err == nil {
		t.Fatal("非法邮箱被接受")
	}
	if _, err := svc.SaveModerationSettings(adminUser(), ModerationSettings{PatrolIntervalHours: 0}); err == nil {
		t.Fatal("越界巡查间隔被接受")
	}
	// 非管理员不能改设置。
	if _, err := svc.SaveModerationSettings(reporterUser(), ModerationSettings{PatrolIntervalHours: 24}); err == nil {
		t.Fatal("非管理员修改了设置")
	}
}
