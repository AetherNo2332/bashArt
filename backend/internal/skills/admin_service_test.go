package skills

import (
	"errors"
	"net/http"
	"reflect"
	"testing"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type skillAdminAuditCall struct {
	actor      *model.User
	action     string
	targetType string
	targetID   string
	summary    string
	metadata   any
}

type skillAdminGateStub struct {
	requireErr error
	auditErr   error
	checks     int
	audits     []skillAdminAuditCall
}

func (g *skillAdminGateStub) RequireAdmin(actor *model.User) error {
	g.checks++
	if g.requireErr != nil {
		return g.requireErr
	}
	if actor.Role != model.UserRoleAdmin {
		return kernel.Forbidden("需要管理员权限")
	}
	return nil
}

func (g *skillAdminGateStub) AppendAudit(actor *model.User, action, targetType, targetID, summary string, metadata any) error {
	g.audits = append(g.audits, skillAdminAuditCall{actor, action, targetType, targetID, summary, metadata})
	return g.auditErr
}

func newSkillAdminTest(t *testing.T) (*AdminService, *model.User, *SkillItem, *skillAdminGateStub) {
	t.Helper()
	catalog, db := newSkillEditTestService(t)
	if err := db.AutoMigrate(&model.BuiltinSkillTombstone{}, &model.SkillCurationAssignment{}, &model.SkillCurationRootAssignment{}); err != nil {
		t.Fatal(err)
	}
	item := createEditableSkill(t, catalog, "owner", true)
	actor := &model.User{ID: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	gate := &skillAdminGateStub{}
	return NewAdminService(catalog, gate), actor, item, gate
}

func TestSkillAdminEveryEntryRejectsBeforeRepositoryAccess(t *testing.T) {
	operations := map[string]func(*AdminService, *model.User) error{
		"list": func(s *AdminService, u *model.User) error {
			_, err := s.AdminSkills(u, AdminSkillListRequest{})
			return err
		},
		"detail": func(s *AdminService, u *model.User) error {
			_, err := s.AdminSkillDetail(u, "skill")
			return err
		},
		"info": func(s *AdminService, u *model.User) error {
			_, err := s.AdminUpdateSkillInfo(u, "skill", AdminSkillInfoRequest{})
			return err
		},
		"status": func(s *AdminService, u *model.User) error {
			_, err := s.AdminSetSkillEnabled(u, "skill", false)
			return err
		},
		"delete": func(s *AdminService, u *model.User) error { return s.AdminDeleteSkill(u, "skill") },
		"files": func(s *AdminService, u *model.User) error {
			_, err := s.AdminSkillPackageFiles(u, "skill")
			return err
		},
		"file": func(s *AdminService, u *model.User) error {
			_, err := s.AdminSkillPackageFile(u, "skill", "SKILL.md")
			return err
		},
		"raw": func(s *AdminService, u *model.User) error {
			_, _, _, err := s.AdminSkillPackageRawFile(u, "skill", "SKILL.md")
			return err
		},
		"edit": func(s *AdminService, u *model.User) error {
			_, err := s.AdminEditSkillPackageFiles(u, "skill", SkillPackageEditRequest{})
			return err
		},
	}
	for _, tc := range []struct {
		name   string
		actor  *model.User
		gate   *skillAdminGateStub
		status int
	}{
		{"anonymous", nil, &skillAdminGateStub{}, http.StatusUnauthorized},
		{"empty_id", &model.User{Role: model.UserRoleAdmin}, &skillAdminGateStub{}, http.StatusUnauthorized},
		{"ordinary", &model.User{ID: "user", Role: model.UserRoleUser}, &skillAdminGateStub{}, http.StatusForbidden},
		{"revoked", &model.User{ID: "admin", Role: model.UserRoleAdmin}, &skillAdminGateStub{requireErr: kernel.Forbidden("权限已撤销")}, http.StatusForbidden},
		{"missing_gate", &model.User{ID: "admin", Role: model.UserRoleAdmin}, nil, http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gate AdminGate
			if tc.gate != nil {
				gate = tc.gate
			}
			admin := NewAdminService(nil, gate)
			for name, operation := range operations {
				t.Run(name, func(t *testing.T) {
					requireAppError(t, operation(admin, tc.actor), tc.status, "")
				})
			}
			if tc.gate != nil && len(tc.gate.audits) != 0 {
				t.Fatal("rejected operation wrote audit")
			}
		})
	}
}

func TestSkillAdminReadsPrivateDisabledFilesWithoutAudit(t *testing.T) {
	admin, actor, created, gate := newSkillAdminTest(t)
	if err := admin.skills.repo.UpdateSkillStatus(created.SkillID, skillStatusDisabled); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.skills.SkillDetail("other", created.SkillID); err == nil {
		t.Fatal("disabled private skill became publicly readable")
	}
	list, err := admin.AdminSkills(actor, AdminSkillListRequest{Status: "disabled"})
	if err != nil || list == nil || len(list.Skills) != 1 || list.Skills[0].Enabled {
		t.Fatalf("admin list = %#v, %v", list, err)
	}
	detail, err := admin.AdminSkillDetail(actor, created.SkillID)
	if err != nil || detail == nil || detail.SkillID != created.SkillID || !detail.IsPrivate {
		t.Fatalf("admin detail = %#v, %v", detail, err)
	}
	files, err := admin.AdminSkillPackageFiles(actor, created.SkillID)
	if err != nil || len(files) == 0 {
		t.Fatalf("admin files = %#v, %v", files, err)
	}
	file, err := admin.AdminSkillPackageFile(actor, created.SkillID, "SKILL.md")
	if err != nil || file == nil || file.Content != created.Instruction {
		t.Fatalf("admin file = %#v, %v", file, err)
	}
	raw, _, name, err := admin.AdminSkillPackageRawFile(actor, created.SkillID, "SKILL.md")
	if err != nil || string(raw) != created.Instruction || name != "SKILL.md" {
		t.Fatalf("admin raw = %q, %q, %v", raw, name, err)
	}
	if gate.checks != 5 || len(gate.audits) != 0 {
		t.Fatalf("read checks = %d, audits = %#v", gate.checks, gate.audits)
	}
}

func TestSkillAdminWritesKeepAuditContract(t *testing.T) {
	admin, actor, created, gate := newSkillAdminTest(t)
	info, err := admin.AdminUpdateSkillInfo(actor, created.SkillID, AdminSkillInfoRequest{
		SkillName: "Updated", Description: "Updated description", Tag: "creative",
	})
	if err != nil || info == nil || info.AdminInfoEditedAt == nil {
		t.Fatalf("update = %#v, %v", info, err)
	}
	if _, err := admin.AdminSetSkillEnabled(actor, created.SkillID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.AdminSetSkillEnabled(actor, created.SkillID, true); err != nil {
		t.Fatal(err)
	}
	req := SkillPackageEditRequest{
		BaseVersionID: created.VersionID,
		Operations:    []SkillPackageFileOperation{{Op: SkillFileOperationWrite, Path: "notes.md", Content: stringPointer("Notes")}},
	}
	edited, err := admin.AdminEditSkillPackageFiles(actor, created.SkillID, req)
	if err != nil || edited == nil || !edited.Changed || edited.Skill.AdminContentEditedAt == nil {
		t.Fatalf("edit = %#v, %v", edited, err)
	}
	req.BaseVersionID = edited.Skill.VersionID
	noop, err := admin.AdminEditSkillPackageFiles(actor, created.SkillID, req)
	if err != nil || noop == nil || noop.Changed {
		t.Fatalf("no-op edit = %#v, %v", noop, err)
	}
	if len(gate.audits) != 4 {
		t.Fatalf("no-op edit added audit: %#v", gate.audits)
	}
	if err := admin.AdminDeleteSkill(actor, created.SkillID); err != nil {
		t.Fatal(err)
	}
	want := []skillAdminAuditCall{
		{actor, "skill.update_info", "skill", created.SkillID, "修改技能基本信息：Updated", map[string]any{"tag": "creative", "sourceType": "markdown"}},
		{actor, "skill.disable", "skill", created.SkillID, "下架技能：Updated", map[string]any{"enabled": false}},
		{actor, "skill.enable", "skill", created.SkillID, "上架技能：Updated", map[string]any{"enabled": true}},
		{actor, "skill.edit_files", "skill", created.SkillID, "编辑技能文件：Updated", map[string]any{"versionId": edited.Skill.VersionID, "operations": 1}},
		{actor, "skill.delete", "skill", created.SkillID, "删除技能：Updated", map[string]any{"sourceType": "zip", "ownerId": "owner"}},
	}
	if !reflect.DeepEqual(gate.audits, want) {
		t.Fatalf("audits = %#v, want %#v", gate.audits, want)
	}
}

func TestSkillAdminAuditErrorsPropagateAfterWrites(t *testing.T) {
	failure := errors.New("audit unavailable")
	operations := map[string]func(*AdminService, *model.User, *SkillItem) error{
		"info": func(s *AdminService, actor *model.User, item *SkillItem) error {
			result, err := s.AdminUpdateSkillInfo(actor, item.SkillID, AdminSkillInfoRequest{SkillName: "Updated", Description: "Updated description", Tag: "creative"})
			if result != nil {
				t.Error("audit failure returned success data")
			}
			return err
		},
		"status": func(s *AdminService, actor *model.User, item *SkillItem) error {
			_, err := s.AdminSetSkillEnabled(actor, item.SkillID, false)
			return err
		},
		"delete": func(s *AdminService, actor *model.User, item *SkillItem) error {
			return s.AdminDeleteSkill(actor, item.SkillID)
		},
		"edit": func(s *AdminService, actor *model.User, item *SkillItem) error {
			_, err := s.AdminEditSkillPackageFiles(actor, item.SkillID, SkillPackageEditRequest{
				BaseVersionID: item.VersionID,
				Operations:    []SkillPackageFileOperation{{Op: SkillFileOperationWrite, Path: "notes.md", Content: stringPointer("Notes")}},
			})
			return err
		},
	}
	for name, operation := range operations {
		t.Run(name, func(t *testing.T) {
			admin, actor, item, gate := newSkillAdminTest(t)
			gate.auditErr = failure
			if err := operation(admin, actor, item); !errors.Is(err, failure) {
				t.Fatalf("audit error = %v", err)
			}
			if len(gate.audits) != 1 {
				t.Fatalf("audit attempts = %d", len(gate.audits))
			}
			saved, err := admin.skills.repo.SkillAnyStatus(item.SkillID)
			if name == "delete" {
				if err == nil {
					t.Fatal("delete did not precede audit")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if name == "info" && saved.Name != "Updated" {
				t.Fatal("info write did not precede audit")
			}
			if name == "status" && saved.Status != skillStatusDisabled {
				t.Fatal("status write did not precede audit")
			}
			if name == "edit" && saved.CurrentVersionID == item.VersionID {
				t.Fatal("file write did not precede audit")
			}
		})
	}
}

func TestSkillAdminRejectedEditsDoNotAudit(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source string
		base   string
		path   string
		status int
	}{
		{"stale_version", "", "stale", "notes.md", http.StatusConflict},
		{"path_traversal", "", "", "../notes.md", http.StatusBadRequest},
		{"github_content", "github", "", "notes.md", http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			admin, actor, item, gate := newSkillAdminTest(t)
			if tc.source != "" {
				if err := admin.skills.repo.UpdateSkillFields(item.SkillID, map[string]any{"source_type": tc.source}); err != nil {
					t.Fatal(err)
				}
			}
			base := item.VersionID
			if tc.base != "" {
				base = tc.base
			}
			_, err := admin.AdminEditSkillPackageFiles(actor, item.SkillID, SkillPackageEditRequest{
				BaseVersionID: base,
				Operations:    []SkillPackageFileOperation{{Op: SkillFileOperationWrite, Path: tc.path, Content: stringPointer("Notes")}},
			})
			requireAppError(t, err, tc.status, "")
			saved, err := admin.skills.repo.SkillAnyStatus(item.SkillID)
			if err != nil || saved.CurrentVersionID != item.VersionID || len(gate.audits) != 0 {
				t.Fatalf("rejected edit changed state or audit: %#v, %v, %#v", saved, err, gate.audits)
			}
		})
	}
}

func TestSkillAdminBuiltinDeletionKeepsTombstoneAndAudit(t *testing.T) {
	admin, actor, item, gate := newSkillAdminTest(t)
	if err := admin.skills.repo.UpdateSkillFields(item.SkillID, map[string]any{"source_type": "builtin", "source": 3}); err != nil {
		t.Fatal(err)
	}
	if err := admin.AdminDeleteSkill(actor, item.SkillID); err != nil {
		t.Fatal(err)
	}
	deleted, err := admin.skills.repo.BuiltinSkillTombstoned(item.SkillID)
	if err != nil || !deleted {
		t.Fatalf("tombstone = %v, %v", deleted, err)
	}
	if len(gate.audits) != 1 || gate.audits[0].action != "skill.delete" {
		t.Fatalf("builtin deletion audits = %#v", gate.audits)
	}
}
