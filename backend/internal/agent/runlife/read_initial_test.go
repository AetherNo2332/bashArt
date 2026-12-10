package runlife

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
	agentruntime "yingce/backend/internal/agent/runtime"
)

type readPolicyProbe struct {
	root                      RootTaskRead
	execution                 ExecutionRead
	rootError, executionError error
	executionReads            int
}

func (p *readPolicyProbe) Root(string, string) (RootTaskRead, error) { return p.root, p.rootError }
func (p *readPolicyProbe) Execution(string, string) (ExecutionRead, error) {
	p.executionReads++
	return p.execution, p.executionError
}
func (p *readPolicyProbe) Missing(err error) bool { return errors.Is(err, errReadMissing) }

var errReadMissing = errors.New("row missing")

func TestReadPolicyRootInputPrecedesExecution(t *testing.T) {
	id := agentruntime.ExecutionID("user", "key")
	probe := &readPolicyProbe{root: RootTaskRead{Identity: ReadIdentity{ID: id, CanvasID: "canvas", Status: "succeeded"}, Operation: "cloud_agent", InputVersion: 1, IdempotencyKey: "key"}, executionError: errors.New("must not read")}
	decision, err := ReadRun(probe, "user", id)
	if err != nil || decision.Source != ReadRootInput || !decision.Legacy || decision.Identity.Status != "completed" || probe.executionReads != 0 {
		t.Fatalf("lost root-first behavior: %+v %v reads=%d", decision, err, probe.executionReads)
	}
}
func TestReadPolicyFallsBackAfterLegacyStorageFailure(t *testing.T) {
	id := agentruntime.ExecutionID("user", "key")
	probe := &readPolicyProbe{rootError: errors.New("legacy lookup failed"), execution: ExecutionRead{Identity: ReadIdentity{ID: id, CanvasID: "canvas", Status: "running"}, Request: agentruntime.CloudAgentRequest{IdempotencyKey: "key", Model: "model"}}}
	decision, err := ReadRun(probe, "user", id)
	if err != nil || decision.Source != ReadExecution || decision.Legacy || decision.Identity.Model != "model" {
		t.Fatalf("execution fallback changed: %+v %v", decision, err)
	}
}
func TestReadPolicyTerminalDamageUsesTrustedTaskCanvas(t *testing.T) {
	probe := &readPolicyProbe{root: RootTaskRead{Identity: ReadIdentity{ID: "legacy", CanvasID: "trusted", Status: "failed"}, Operation: "cloud_agent", DecodeError: errors.New("compacted")}, execution: ExecutionRead{Identity: ReadIdentity{CanvasID: "untrusted", Status: "running"}, DecodeError: errors.New("damaged")}}
	decision, err := ReadLegacyRun(probe, "user", "legacy")
	if err != nil || decision.Source != ReadMinimal || !decision.Legacy || decision.Identity.CanvasID != "trusted" {
		t.Fatalf("unsafe terminal projection: %+v %v", decision, err)
	}
}
func TestReadPolicyRejectsRunningDamageAndWrongIdentity(t *testing.T) {
	for _, execution := range []ExecutionRead{{Identity: ReadIdentity{ID: "bad", Status: "running"}, DecodeError: errors.New("bad checkpoint")}, {Identity: ReadIdentity{ID: "wrong", Status: "running"}, Request: agentruntime.CloudAgentRequest{IdempotencyKey: "key"}}} {
		probe := &readPolicyProbe{rootError: errReadMissing, execution: execution}
		if _, err := ReadRun(probe, "user", "run"); err == nil {
			t.Fatal("unsafe execution became readable")
		}
	}
}
func TestEnsureReadableExecutionNeverReseedsExistingRow(t *testing.T) {
	writes := 0
	err := EnsureReadableExecution(true, func() error { return nil }, func(err error) bool { return errors.Is(err, errReadMissing) }, func() error { writes++; return nil })
	if err != nil || writes != 0 {
		t.Fatalf("existing row overwritten: %v writes=%d", err, writes)
	}
	cause := errors.New("seed CAS failed")
	err = EnsureReadableExecution(true, func() error { return errReadMissing }, func(err error) bool { return errors.Is(err, errReadMissing) }, func() error { return cause })
	if !errors.Is(err, cause) {
		t.Fatalf("seed cause lost: %v", err)
	}
}

type initialProbe struct {
	events     []InitialEvent
	eventError error
	titleError error
	reads      int
}

func (p *initialProbe) ParentTitle(string, string) (string, error) {
	p.reads++
	return "inherited", p.titleError
}
func (p *initialProbe) Event(event InitialEvent) error {
	p.events = append(p.events, event)
	return p.eventError
}
func TestInitialExecutionBindingTitleAndEventOrder(t *testing.T) {
	now := time.Now()
	probe := &initialProbe{}
	input := InitialExecution{UserID: "user", ID: "run", CanvasID: "canvas", ParentID: "parent", ConversationID: "conversation", Request: agentruntime.CloudAgentRequest{CanvasID: "canvas"}, HasCapabilities: true, HasContext: true, DefinitionID: "agent", ContextVersion: 3, Conversation: &InitialConversation{Name: "child", ParentID: "parent-conversation", ParentName: "parent-name"}, SkillRuntimeMode: "pi-native", Skills: []InitialSkill{{ID: "skill", NativeName: "native", Name: "Skill", VersionLabel: "  ", Version: " v2 "}}, Now: now}
	run, err := NewExecution(input, probe)
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "queued" || run.Engine != "pi" || run.Revision != 1 || run.Title != "child" || run.AgentDefinitionID != "agent" || run.ScopeID != "canvas" || run.AgentContextVersion != 3 || run.CreatedAt != now {
		t.Fatalf("initial row changed: %+v", run)
	}
	if len(probe.events) != 2 || probe.events[0].Kind != "conversation_parent" || probe.events[1].Kind != "native_skill_enabled" {
		t.Fatalf("initial event order changed: %+v", probe.events)
	}
	var skill struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(probe.events[1].Payload, &skill); err != nil || skill.Version != "v2" {
		t.Fatalf("version fallback changed: %+v %v", skill, err)
	}
}
func TestInitialExecutionParentReadFailureAndEventError(t *testing.T) {
	probe := &initialProbe{titleError: errors.New("legacy parent unavailable")}
	run, err := NewExecution(InitialExecution{ParentID: "parent"}, probe)
	if err != nil || run.Title != "" {
		t.Fatalf("best effort title read changed: %+v %v", run, err)
	}
	cause := errors.New("event encode failed")
	probe.eventError = cause
	_, err = NewExecution(InitialExecution{Conversation: &InitialConversation{ParentID: "parent"}}, probe)
	if !errors.Is(err, cause) {
		t.Fatalf("event cause lost: %v", err)
	}
}
func TestReadAndInitialPortsRejectTypedNil(t *testing.T) {
	var reader *readPolicyProbe
	if _, err := ReadRun(reader, "user", "run"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil reader accepted: %v", err)
	}
	var initial *initialProbe
	if _, err := NewExecution(InitialExecution{}, initial); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil initial host accepted: %v", err)
	}
}
