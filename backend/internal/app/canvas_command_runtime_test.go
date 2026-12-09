package app

import (
	"errors"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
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
	svc := &Service{repo: repository.New(db)}
	injectCanvasCreationTestRuntime(t, svc)
	return svc
}

func TestCanvasCommandServicesStrictRequiresRepository(t *testing.T) {
	service := &Service{}
	if _, _, err := service.CanvasCommandServicesStrict(); !errors.Is(err, commands.ErrRepositoryRequired) {
		t.Fatalf("nil repository error = %v, want ErrRepositoryRequired", err)
	}
	cmds, tasks := service.CanvasCommandServices()
	if cmds != nil || tasks != nil {
		t.Fatal("uninjected authorities must not be constructed")
	}
	if service.canvasCommandErr != nil {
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
	if cmds != nil {
		t.Fatal("uninjected command service must be nil")
	}
	if _, _, err := service.CanvasCommandServicesStrict(); !errors.Is(err, commands.ErrRepositoryRequired) {
		t.Fatalf("strict construction error = %v, want ErrRepositoryRequired", err)
	}
	if service.canvasCommandErr != nil {
		t.Fatalf("cached error = %v", service.canvasCommandErr)
	}
	if _, err := service.CanvasTaskResultSink(); !errors.Is(err, canvasapp.ErrUnavailable) {
		t.Fatalf("uninjected result sink: %v", err)
	}
}
