package materializer

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/database"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	tasks "yingce/backend/internal/task/canvasbinding"
)

// fixtureSubmitter mirrors the task facade submitter used by canvasbinding
// tests: it prepares a queued task and commits it inside the command
// transaction.
type fixtureSubmitter struct {
	calls int
}

func (f *fixtureSubmitter) Prepare(_ context.Context, p identity.Principal, req tasks.TaskRequest) (tasks.PreparedTask, error) {
	f.calls++
	return tasks.PreparedTask{Task: model.Task{ID: fmt.Sprintf("task-%d", f.calls), UserID: p.OwnerID, Type: "canvas_" + req.Mode, Prompt: req.Prompt, Status: model.TaskStatusQueued, InputJSON: `{}`}}, nil
}

func (f *fixtureSubmitter) Commit(_ context.Context, tx *repository.Repository, prepared tasks.PreparedTask) error {
	return tx.InsertPreparedCanvasTask(&prepared.Task)
}

func (f *fixtureSubmitter) Wake() {}

// fixture wires the real canvas materializer behind the task facade so tests can
// submit through the capability contract and materialize in the canvas domain.
type fixture struct {
	service   *tasks.Service
	engine    *Service
	db        *gorm.DB
	repo      *repository.Repository
	commands  *commands.Service
	principal identity.Principal
	request   tasks.SubmitRequest
	submitter *fixtureSubmitter
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "tasks.db")+"?_busy_timeout=5000&_journal_mode=WAL"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sql, _ := db.DB(); _ = sql.Close() })
	if err = db.AutoMigrate(&model.User{}, &model.Task{}, &model.CanvasProject{}, &model.CanvasEditLease{}, &model.Resource{}, &model.Asset{}); err != nil {
		t.Fatal(err)
	}
	if err = database.MigrateCanvasCommands(db); err != nil {
		t.Fatal(err)
	}
	if err = database.MigrateCanvasTasks(db); err != nil {
		t.Fatal(err)
	}
	db.Create(&model.User{ID: "owner", Status: model.UserStatusActive})
	repo := repository.New(db)
	cs := commands.NewService(repo, commands.ServiceOptions{})
	p := identity.Principal{ID: "owner", OwnerID: "owner", Role: "owner", ClientID: "client", Scopes: []string{"canvas.read", "canvas.write", "generation.submit"}}
	snap, err := cs.Create(context.Background(), p, commands.CreateCanvasRequest{ClientID: "client", OperationID: "create"})
	if err != nil {
		t.Fatal(err)
	}
	x, y := 0.0, 0.0
	_, err = cs.Execute(context.Background(), p, commands.Command{Protocol: 1, CanvasID: snap.CanvasID, DocumentEpoch: snap.DocumentEpoch, ClientID: "client", OperationID: "node", BaseRevision: snap.Revision, Operations: []commands.Operation{{Type: "add_node", ID: "target", NodeType: "text", X: &x, Y: &y}}})
	if err != nil {
		t.Fatal(err)
	}
	snap, err = cs.ReadSnapshot(context.Background(), p, snap.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	submitter := &fixtureSubmitter{}
	engine := New(repo, cs)
	service := tasks.NewService(repo, cs, submitter, tasks.ServiceOptions{MaterializerFactory: func(repo *repository.Repository, cs *commands.Service, options tasks.MaterializerOptions) tasks.MaterializerPort {
		return New(repo, cs, Options{PrepareOutput: options.PrepareOutput, ValidateOutputs: options.ValidateOutputs})
	}})
	request := tasks.SubmitRequest{Command: commands.Command{Protocol: 1, CanvasID: snap.CanvasID, DocumentEpoch: snap.DocumentEpoch, ClientID: "client", OperationID: "submit", BaseRevision: snap.Revision}, TargetNodeID: "target", Task: tasks.TaskRequest{Mode: "text", Prompt: "hello"}}
	return &fixture{service: service, engine: engine, db: db, repo: repo, commands: cs, principal: p, request: request, submitter: submitter}
}
