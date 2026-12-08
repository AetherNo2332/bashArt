package sms

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"

	sender "github.com/casdoor/go-sms-sender"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type notificationTestHost struct{}

func (notificationTestHost) RequireAdmin(actor *model.User) error {
	return channeladmin.RequireAdmin(actor)
}
func (notificationTestHost) EncryptSecret(value string) (string, error) {
	return "encrypted:" + value, nil
}
func (notificationTestHost) DecryptSecret(value string) (string, error) {
	return strings.TrimPrefix(value, "encrypted:"), nil
}
func (notificationTestHost) SettingsEncryptionKey() ([]byte, error) {
	return []byte("sms-test-settings-key-32-bytes!!!"), nil
}

func newNotificationTestService(t *testing.T) (*Service, *gorm.DB, *model.User) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+kernel.NewID()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.SMSChannel{}, &model.SMSRecord{}, &model.NotificationQuota{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	svc := New(repository.New(db), notificationTestHost{}, func(id string) (bool, error) {
		if id != PluginAliyun {
			t.Fatalf("plugin ID = %q", id)
		}
		return true, nil
	})
	return svc, db, &model.User{ID: "sms-admin", Role: model.UserRoleAdmin}
}

func notificationChannelRequest(enabled bool) ChannelRequest {
	return ChannelRequest{
		Name: "SMS channel", Provider: Aliyun, Enabled: enabled, DailyLimit: 10,
		SignName: "Test", AccessID: "test-access-id", AccessKey: "test-access-key",
		Templates: []Template{{Purpose: "login", TemplateID: "login-template", Parameters: []Parameter{{Name: "code", Value: "code"}}}},
	}
}

func TestSMSChannelWritesPreserveAdminAudits(t *testing.T) {
	svc, db, actor := newNotificationTestService(t)
	channel, err := svc.SaveChannel(actor, "", notificationChannelRequest(false))
	if err != nil {
		t.Fatal(err)
	}
	var saved model.AdminAuditEvent
	if err := db.Where("action = ?", "sms.channel.save").First(&saved).Error; err != nil {
		t.Fatal(err)
	}
	var metadata struct {
		Provider string `json:"provider"`
		Enabled  bool   `json:"enabled"`
	}
	if err := json.Unmarshal([]byte(saved.MetadataJSON), &metadata); err != nil {
		t.Fatal(err)
	}
	if saved.ActorUserID != actor.ID || saved.TargetType != "sms_channel" || saved.TargetID != channel.ID || saved.Summary != "保存短信渠道" || metadata.Provider != Aliyun || metadata.Enabled {
		t.Fatalf("save audit = %+v", saved)
	}
	if strings.Contains(saved.MetadataJSON, "test-access") {
		t.Fatal("audit exposes channel credentials")
	}
	if err := svc.DeleteChannel(actor, channel.ID); err != nil {
		t.Fatal(err)
	}
	var deleted model.AdminAuditEvent
	if err := db.Where("action = ?", "sms.channel.delete").First(&deleted).Error; err != nil {
		t.Fatal(err)
	}
	if deleted.ActorUserID != actor.ID || deleted.TargetType != "sms_channel" || deleted.TargetID != channel.ID || deleted.Summary != "删除短信渠道" || deleted.MetadataJSON != "" {
		t.Fatalf("delete audit = %+v", deleted)
	}
}

func TestSMSChannelWritesReturnAuditFailures(t *testing.T) {
	for _, operation := range []string{"save", "delete"} {
		t.Run(operation, func(t *testing.T) {
			svc, db, actor := newNotificationTestService(t)
			channel, err := svc.SaveChannel(actor, "", notificationChannelRequest(false))
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Migrator().DropTable(&model.AdminAuditEvent{}); err != nil {
				t.Fatal(err)
			}
			if operation == "save" {
				if result, err := svc.SaveChannel(actor, "", notificationChannelRequest(false)); err == nil || result != nil {
					t.Fatalf("save result = %+v, error = %v", result, err)
				}
			} else if err := svc.DeleteChannel(actor, channel.ID); err == nil {
				t.Fatal("delete ignored audit failure")
			}
		})
	}
}

func TestSMSTestChannelGeneratesCodeAndPreservesRecordPrivacy(t *testing.T) {
	svc, _, actor := newNotificationTestService(t)
	channel, err := svc.SaveChannel(actor, "", notificationChannelRequest(true))
	if err != nil {
		t.Fatal(err)
	}
	called := false
	svc.send = func(_ context.Context, row model.SMSChannel, template Template, id, key, phone, code string) (sender.SendResult, error) {
		called = true
		if row.ID != channel.ID || template.Purpose != "login" || id != "test-access-id" || key != "test-access-key" || phone != "+8613812345678" || !regexp.MustCompile(`^[0-9]{6}$`).MatchString(code) {
			t.Fatal("test send did not receive the selected channel, credentials, normalized phone and six-digit code")
		}
		return sender.SendResult{State: "accepted", RequestID: "test-request"}, nil
	}
	record, err := svc.TestChannel(actor, context.Background(), channel.ID, "login", "13812345678")
	if err != nil || record == nil || !called {
		t.Fatalf("test send result = %+v, called = %v, error = %v", record, called, err)
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if record.Purpose != "test:login" || record.State != "accepted" || record.TargetHash == "" || strings.Contains(string(encoded), "13812345678") || strings.Contains(string(encoded), record.TargetHash) {
		t.Fatalf("test send record = %s", encoded)
	}
}

func TestSMSPluginDisabledOrFailedPreventsSending(t *testing.T) {
	pluginErr := errors.New("plugin state unavailable")
	for _, statusErr := range []error{nil, pluginErr} {
		svc, db, actor := newNotificationTestService(t)
		channel, err := svc.SaveChannel(actor, "", notificationChannelRequest(true))
		if err != nil {
			t.Fatal(err)
		}
		svc.pluginEnabled = func(string) (bool, error) { return false, statusErr }
		svc.send = func(context.Context, model.SMSChannel, Template, string, string, string, string) (sender.SendResult, error) {
			t.Fatal("unavailable plugin reached SMS transport")
			return sender.SendResult{}, nil
		}
		if _, err := svc.TestChannel(actor, context.Background(), channel.ID, "login", "13812345678"); err == nil || (statusErr != nil && !errors.Is(err, statusErr)) {
			t.Fatalf("test send error = %v, plugin error = %v", err, statusErr)
		}
		if _, err := svc.SaveChannel(actor, "", notificationChannelRequest(true)); err == nil {
			t.Fatal("enabled channel saved with unavailable plugin")
		}
		var count int64
		if err := db.Model(&model.SMSRecord{}).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("records with unavailable plugin = %d, error = %v", count, err)
		}
	}
}

func TestSMSOperationsRejectNonAdmin(t *testing.T) {
	svc, db, admin := newNotificationTestService(t)
	channel, err := svc.SaveChannel(admin, "", notificationChannelRequest(false))
	if err != nil {
		t.Fatal(err)
	}
	for _, actor := range []*model.User{nil, {ID: "ordinary-user", Role: model.UserRoleUser}} {
		if _, err := svc.SaveChannel(actor, "", notificationChannelRequest(false)); err == nil {
			t.Fatal("non-admin saved SMS channel")
		}
		if err := svc.DeleteChannel(actor, channel.ID); err == nil {
			t.Fatal("non-admin deleted SMS channel")
		}
		if _, err := svc.TestChannel(actor, context.Background(), channel.ID, "login", "13812345678"); err == nil {
			t.Fatal("non-admin sent test SMS")
		}
	}
	var count int64
	if err := db.Model(&model.AdminAuditEvent{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("unauthorized operations changed audit history, count = %d, error = %v", count, err)
	}
}
