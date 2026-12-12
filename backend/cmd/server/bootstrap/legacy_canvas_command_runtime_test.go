package bootstrap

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

func canvasRuntimeTestService(t *testing.T) *Host {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/runtime.db"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() })
	if err = db.AutoMigrate(&model.User{}, &model.CanvasProject{}, &model.Task{}); err != nil {
		t.Fatal(err)
	}
	svc := &Host{repo: repository.New(db)}
	injectCanvasCreationTestRuntime(t, svc)
	return svc
}

func TestCanvasCommandServicesStrictRequiresRepository(t *testing.T) {
	service := &Host{}
	if _, _, err := service.CanvasCommandServicesStrict(); !errors.Is(err, commands.ErrRepositoryRequired) {
		t.Fatalf("nil repository error = %v, want ErrRepositoryRequired", err)
	}
	cmds, tasks := service.CanvasCommands, service.CanvasTasks
	if cmds != nil || tasks != nil {
		t.Fatal("uninjected authorities must not be constructed")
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
	if service.CanvasService == nil {
		t.Fatal("canvas runtime not installed")
	}
	sink := service.CanvasResultSink
	if sink == nil {
		t.Fatal("result sink is nil")
	}
	if service.canvasResultRouter == nil {
		t.Fatal("result router not retained")
	}
}

func TestCanvasCommandServicesDenyAllWhenStrictConstructionFails(t *testing.T) {
	service := &Host{}
	cmds := service.CanvasCommands
	if cmds != nil {
		t.Fatal("uninjected command service must be nil")
	}
	if _, _, err := service.CanvasCommandServicesStrict(); !errors.Is(err, commands.ErrRepositoryRequired) {
		t.Fatalf("strict construction error = %v, want ErrRepositoryRequired", err)
	}
	if service.CanvasResultSink != nil {
		t.Fatal("uninjected result sink must be nil")
	}
}
