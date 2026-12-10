package runops

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

type cliSessionFixture struct {
	row            CLISession
	denied         bool
	creates, loads int
	execution      *cliExecutionFixture
}

func (f *cliSessionFixture) RequireCanvas(string, string) error {
	if f.denied {
		return errors.New("denied")
	}
	return nil
}
func (f *cliSessionFixture) Load(string, string) (CLISession, error) { f.loads++; return f.row, nil }
func (f *cliSessionFixture) Create(seed CLISeed) (CLISession, error) {
	f.creates++
	f.row = CLISession{ID: seed.ID, UserID: seed.UserID, CanvasID: seed.CanvasID, Engine: CLIEngine}
	f.execution.id = seed.ID
	return f.row, nil
}
func (f *cliSessionFixture) Execution(CLISession) (CLIExecution, error) { return f.execution, nil }

type cliCatalogFixture struct{}

func (cliCatalogFixture) Tools() json.RawMessage { return json.RawMessage("[]") }
func (cliCatalogFixture) Runnable(string) bool   { return false }
func (cliCatalogFixture) WriteTool(string) bool  { return false }
func (cliCatalogFixture) NextCallID() string     { return "cli-call" }

type cliExecutionFixture struct {
	id                         string
	begins, dispatches, closes int
	approval                   *CLIApproval
}

func (f *cliExecutionFixture) RunID() string                   { return f.id }
func (f *cliExecutionFixture) Approval() (*CLIApproval, error) { return f.approval, nil }
func (f *cliExecutionFixture) Begin(canvasruntime.Call) error  { f.begins++; return nil }
func (f *cliExecutionFixture) InjectToken(call canvasruntime.Call) (canvasruntime.Call, error) {
	return call, nil
}
func (f *cliExecutionFixture) RecordTokenError(canvasruntime.Call, error) error { return nil }
func (f *cliExecutionFixture) Dispatch(canvasruntime.Call) error                { f.dispatches++; return nil }
func (f *cliExecutionFixture) CanonicalContent(string) string {
	return `{"output":"canonical receipt"}`
}
func (f *cliExecutionFixture) Close() error { f.closes++; return nil }

func TestCLISessionUnavailableFailsClosed(t *testing.T) {
	var sessions *cliSessionFixture
	if _, err := NewCLI(sessions, cliCatalogFixture{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("typed nil accepted: %v", err)
	}
	var cli *CLI
	if _, err := cli.ExecuteCanvasCommand("user", "canvas", "", "pwd"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil CLI accepted: %v", err)
	}
}

func TestCLISessionAdmissionPrecedesCreation(t *testing.T) {
	f := &cliSessionFixture{execution: &cliExecutionFixture{}}
	cli, err := NewCLI(f, cliCatalogFixture{})
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []struct{ canvas, command string }{{" ", "pwd"}, {"canvas", strings.Repeat("画", CLICommandMaxRunes+1)}} {
		if _, err := cli.ExecuteCanvasCommand("user", input.canvas, "", input.command); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
	f.denied = true
	if _, err := cli.ExecuteCanvasCommand("user", "canvas", "", "pwd"); err == nil {
		t.Fatal("unauthorized canvas accepted")
	}
	if f.creates != 0 || f.loads != 0 || f.execution.dispatches != 0 {
		t.Fatalf("admission performed effects: %+v", f)
	}
}

func TestCLISessionIdentityAndCanonicalReceipt(t *testing.T) {
	f := &cliSessionFixture{execution: &cliExecutionFixture{}}
	cli, err := NewCLI(f, cliCatalogFixture{})
	if err != nil {
		t.Fatal(err)
	}
	first, err := cli.ExecuteCanvasCommand("user", " canvas ", "", "pwd")
	if err != nil {
		t.Fatal(err)
	}
	if first.SessionID == "" || first.SessionID == CLIEngine || f.row.CanvasID != "canvas" {
		t.Fatalf("invalid new identity: %+v", first)
	}
	again, err := cli.ExecuteCanvasCommand("user", "canvas", first.SessionID, "pwd")
	if err != nil {
		t.Fatal(err)
	}
	if again.SessionID != first.SessionID || again.Receipt != `{"output":"canonical receipt"}` {
		t.Fatalf("identity or receipt changed: %+v", again)
	}
	if f.creates != 1 || f.loads != 1 || f.execution.closes != 2 {
		t.Fatalf("wrong lifecycle: %+v", f)
	}
}

func TestCLISessionOwnershipAndApprovalPreventDispatch(t *testing.T) {
	f := &cliSessionFixture{row: CLISession{ID: "session", UserID: "other", CanvasID: "canvas", Engine: CLIEngine}, execution: &cliExecutionFixture{id: "session"}}
	cli, err := NewCLI(f, cliCatalogFixture{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cli.ExecuteCanvasCommand("user", "canvas", "session", "pwd"); err == nil {
		t.Fatal("foreign session accepted")
	}
	f.row.UserID = "user"
	f.row.Engine = "pi"
	if _, err := cli.ExecuteCanvasCommand("user", "canvas", "session", "pwd"); err == nil {
		t.Fatal("worker session accepted")
	}
	f.row.Engine = CLIEngine
	f.row.CanvasID = "other"
	if _, err := cli.ExecuteCanvasCommand("user", "canvas", "session", "pwd"); err == nil {
		t.Fatal("foreign canvas accepted")
	}
	f.row.CanvasID = "canvas"
	f.execution.approval = &CLIApproval{ID: "approval", Preview: json.RawMessage("null")}
	result, err := cli.ExecuteCanvasCommand("user", "canvas", "session", "pwd")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "waiting_approval" || result.ApprovalID != "approval" {
		t.Fatalf("lost approval: %+v", result)
	}
	if f.execution.begins != 0 || f.execution.dispatches != 0 || f.execution.closes != 0 {
		t.Fatalf("pending approval executed: %+v", f.execution)
	}
}
