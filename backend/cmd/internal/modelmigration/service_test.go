package modelmigration

import (
	"errors"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"path/filepath"
	"testing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func migrationFixture(t *testing.T) (*gorm.DB, *Service, *model.User, logicalmodel.LogicalModelRequest) {
	t.Helper()
	t.Setenv("REDIS_URL", "")
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "models.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.IDSequence{}, &model.ModelChannel{}, &model.ChannelModel{}, &model.ChannelModelPriceTier{}, &model.LogicalModel{}, &model.LogicalModelRevision{}, &model.LogicalModelRoute{}, &model.AdminAuditEvent{}, &model.Task{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	channel := model.ModelChannel{ID: "CHANNEL_000001", Scope: model.ChannelScopeSystem, Enabled: true, Name: "migration"}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	cm := model.ChannelModel{ID: "MODEL_000001", ChannelID: channel.ID, ModelKey: "gpt-4o", Capability: "text", Protocol: "openai-chat-completions", CapabilityConfigJSON: `{"version":1,"text":{"contextWindowTokens":128000,"maxOutputTokens":4096}}`, Enabled: true, PriceConfigured: true}
	if err := db.Create(&cm).Error; err != nil {
		t.Fatal(err)
	}
	tier := model.ChannelModelPriceTier{ID: "PTIER_000001", ChannelModelID: cm.ID, SelectorJSON: `{}`, SelectorKey: `{}`, Enabled: true, PriceConfigured: true, BillingMode: "fixed_request", UnitPriceMicrocredits: 123}
	if err := db.Create(&tier).Error; err != nil {
		t.Fatal(err)
	}
	svc, err := New(repository.New(db), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	actor := &model.User{ID: "migration-admin", Role: model.UserRoleAdmin}
	request := logicalmodel.LogicalModelRequest{Code: "migration-family", Name: "Migration family", Capability: "text", Enabled: true, PricePolicy: "channel", CapabilitySpec: generation.CapabilitySpec{Version: 1, Capability: "text"}, Routes: []logicalmodel.LogicalRouteRequest{{ChannelModelID: cm.ID, Enabled: true, Weight: 1}}}
	return db, svc, actor, request
}

func TestMigrationOwnerSaveResolveInvalidateArchive(t *testing.T) {
	db, svc, actor, request := migrationFixture(t)
	created, err := svc.SaveAdminLogicalModel(actor, "", request)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := svc.ResolveLogicalModel(created.ID, logicalmodel.Intent{Capability: "text"})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.ChannelModel.ID != request.Routes[0].ChannelModelID || resolved.PriceTier == nil || resolved.PriceTier.ID != "PTIER_000001" {
		t.Fatalf("production route/price tier missing: %#v", resolved)
	}
	firstRevision := resolved.Revision.ID
	request.Name = "Updated family"
	updated, err := svc.SaveAdminLogicalModel(actor, created.ID, request)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err = svc.ResolveLogicalModel(created.ID, logicalmodel.Intent{Capability: "text"})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Revision.ID == firstRevision || resolved.Revision.ID != updated.ActiveRevisionID || resolved.LogicalModel.Name != request.Name {
		t.Fatal("save did not invalidate loaded catalog")
	}
	if _, err := svc.ResolveLogicalModel(created.ID, logicalmodel.Intent{Capability: "video"}); err == nil {
		t.Fatal("resolver accepted mismatched capability")
	}
	active := model.Task{ID: "active-task", LogicalModelID: created.ID, Status: model.TaskStatusQueued}
	if err := db.Create(&active).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteAdminLogicalModel(actor, created.ID); err == nil {
		t.Fatal("archive accepted active task")
	}
	if err := db.Model(&active).Update("status", model.TaskStatusSucceeded).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteAdminLogicalModel(actor, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ResolveLogicalModel(created.ID, logicalmodel.Intent{Capability: "text"}); err == nil {
		t.Fatal("archived model remained routable in loaded catalog")
	}
	var audits []model.AdminAuditEvent
	if err := db.Where("target_id = ?", created.ID).Order("created_at").Find(&audits).Error; err != nil {
		t.Fatal(err)
	}
	if len(audits) != 3 || audits[0].Action != "logical_model.create" || audits[1].Action != "logical_model.update" || audits[2].Action != "logical_model.archive" {
		t.Fatalf("audit sequence lost: %#v", audits)
	}
	var revisions int64
	if err := db.Model(&model.LogicalModelRevision{}).Where("logical_model_id = ?", created.ID).Count(&revisions).Error; err != nil {
		t.Fatal(err)
	}
	if revisions != 2 {
		t.Fatalf("revision history changed: %d", revisions)
	}
}

func TestMigrationOwnerSourceAndPermissions(t *testing.T) {
	db, svc, actor, request := migrationFixture(t)
	if _, err := svc.SaveAdminLogicalModel(&model.User{ID: "ordinary"}, "", request); err == nil {
		t.Fatal("non-admin save accepted")
	}
	if _, err := svc.SaveAdminLogicalModel(nil, "", request); err == nil {
		t.Fatal("anonymous save accepted")
	}
	request.SourceChannelModelID = "missing"
	if _, err := svc.SaveAdminLogicalModel(actor, "", request); err == nil {
		t.Fatal("unknown source accepted")
	}
	request.SourceChannelModelID = "MODEL_000001"
	request.Routes = nil
	created, err := svc.SaveAdminLogicalModel(actor, "", request)
	if err != nil {
		t.Fatal(err)
	}
	var stored model.LogicalModel
	if err := db.First(&stored, "id = ?", created.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.SourceChannelModelID != request.SourceChannelModelID {
		t.Fatalf("source ID lost through JSON: %#v", stored)
	}
	if err := svc.DeleteAdminLogicalModel(actor, stored.ID); err == nil {
		t.Fatal("source-managed model was archived")
	}
	if _, err := svc.ResolveLogicalModel(stored.ID, logicalmodel.Intent{Capability: "text"}); err != nil {
		t.Fatal(err)
	}
}

func TestMigrationOwnerNilFailsClosed(t *testing.T) {
	for _, svc := range []*Service{nil, {}} {
		if _, err := svc.SaveAdminLogicalModel(nil, "", logicalmodel.LogicalModelRequest{}); !errors.Is(err, logicalmodel.ErrRuntimeUnavailable) {
			t.Fatalf("nil save: %v", err)
		}
		if err := svc.DeleteAdminLogicalModel(nil, "missing"); !errors.Is(err, logicalmodel.ErrRuntimeUnavailable) {
			t.Fatalf("nil delete: %v", err)
		}
		if _, err := svc.ResolveLogicalModel("missing", logicalmodel.Intent{}); !errors.Is(err, logicalmodel.ErrRuntimeUnavailable) {
			t.Fatalf("nil resolve: %v", err)
		}
	}
}
