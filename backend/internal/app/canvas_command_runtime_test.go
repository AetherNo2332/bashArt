package app

import (
	"context"
	"errors"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func canvasRuntimeTestService(t *testing.T) *Service {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/runtime.db"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() })
	if err = db.AutoMigrate(&model.User{}, &model.CanvasProject{}, &model.Task{}); err != nil {
		t.Fatal(err)
	}
	return &Service{repo: repository.New(db)}
}

func TestCanvasCommandServicesStrictRequiresRepository(t *testing.T) {
	service := &Service{}
	if _, _, err := service.CanvasCommandServicesStrict(); !errors.Is(err, commands.ErrRepositoryRequired) {
		t.Fatalf("nil repository error = %v, want ErrRepositoryRequired", err)
	}
	cmds, tasks := service.CanvasCommandServices()
	if cmds == nil || tasks == nil {
		t.Fatal("fail-closed services must still be returned")
	}
	if !errors.Is(service.canvasCommandErr, commands.ErrRepositoryRequired) {
		t.Fatalf("cached construction error = %v", service.canvasCommandErr)
	}
}

func TestCanvasCommandServicesStrictWiresAuthorizerAndSink(t *testing.T) {
	service := canvasRuntimeTestService(t)
	cmds, tasks, err := service.CanvasCommandServicesStrict()
	if err != nil {
		t.Fatal(err)
	}
	if cmds == nil || tasks == nil {
		t.Fatal("strict services are nil")
	}
	if !service.canvasCommandMode {
		t.Fatal("canvas command mode not enabled")
	}
	sink, err := service.CanvasTaskResultSink()
	if err != nil || sink == nil {
		t.Fatalf("result sink = %v, %v", sink, err)
	}
	if service.canvasResultRouter == nil {
		t.Fatal("result router not retained")
	}
	if service.canvasCommandErr != nil {
		t.Fatalf("construction error = %v", service.canvasCommandErr)
	}
}

func TestCanvasCommandServicesDenyAllWhenStrictConstructionFails(t *testing.T) {
	service := &Service{}
	cmds, _ := service.CanvasCommandServices()
	if cmds == nil {
		t.Fatal("fail-closed service is nil")
	}
	if _, _, err := service.CanvasCommandServicesStrict(); !errors.Is(err, commands.ErrRepositoryRequired) {
		t.Fatalf("strict construction error = %v, want ErrRepositoryRequired", err)
	}
	if !errors.Is(service.canvasCommandErr, commands.ErrRepositoryRequired) {
		t.Fatalf("cached error = %v", service.canvasCommandErr)
	}
	if err := denyCanvasCommand(context.Background(), nil, identity.Principal{}, "", "canvas.write"); !errors.Is(err, commands.ErrAuthorizeRequired) {
		t.Fatalf("deny-all authorizer = %v, want ErrAuthorizeRequired", err)
	}
}
