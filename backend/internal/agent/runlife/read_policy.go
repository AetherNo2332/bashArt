package runlife

import (
	"reflect"
	"time"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

// ReadIdentity is independent of the legacy task / durable execution storage
// representation. No checkpoint or business payload is exposed here.
type ReadIdentity struct {
	ID, CanvasID, Status, Model string
	CreatedAt, UpdatedAt        time.Time
}
type RootTaskRead struct {
	Identity       ReadIdentity
	Operation      string
	InputVersion   int
	IdempotencyKey string
	DecodeError    error
}
type ExecutionRead struct {
	Identity    ReadIdentity
	Request     agentruntime.CloudAgentRequest
	DecodeError error
}
type ReadDecision struct {
	Identity ReadIdentity
	Source   string
	Legacy   bool
}

const (
	ReadRootInput       = "root_input"
	ReadLegacyExecution = "legacy_execution"
	ReadExecution       = "execution"
	ReadMinimal         = "minimal"
)

type RunReadPort interface {
	Root(string, string) (RootTaskRead, error)
	Execution(string, string) (ExecutionRead, error)
	Missing(error) bool
}

func unavailableReadPort(port RunReadPort) bool {
	return unavailableLifecyclePort(port)
}
func unavailableLifecyclePort(port any) bool {
	if port == nil {
		return true
	}
	value := reflect.ValueOf(port)
	switch value.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Func, reflect.Slice, reflect.Chan:
		return value.IsNil()
	}
	return false
}
func readError(port RunReadPort, err error) error {
	if port.Missing(err) {
		return kernel.NotFound("Agent 运行不存在")
	}
	return err
}
func legacyTaskTerminal(status string) bool {
	return status == "succeeded" || status == "failed" || status == "cancelled"
}
func RootReadIdentity(identity ReadIdentity) ReadIdentity {
	if identity.Status == "succeeded" {
		identity.Status = "completed"
	}
	return identity
}

// ReadLegacyRun retains the root-input-first contract, including the safe
// display-only projection when a terminal task or execution cannot be decoded.
func ReadLegacyRun(port RunReadPort, userID, id string) (ReadDecision, error) {
	if unavailableReadPort(port) {
		return ReadDecision{}, ErrUnavailable
	}
	root, err := port.Root(userID, id)
	if err != nil {
		return ReadDecision{}, readError(port, err)
	}
	if root.Operation != "cloud_agent" {
		return ReadDecision{}, kernel.NotFound("Agent 运行不存在")
	}
	if root.DecodeError == nil && root.InputVersion == 1 && root.Identity.ID == agentruntime.ExecutionID(userID, root.IdempotencyKey) {
		return ReadDecision{Identity: RootReadIdentity(root.Identity), Source: ReadRootInput, Legacy: true}, nil
	}
	execution, err := port.Execution(userID, id)
	if err != nil {
		return ReadDecision{}, readError(port, err)
	}
	return legacyExecutionRead(userID, root, execution)
}
func legacyExecutionRead(userID string, root RootTaskRead, execution ExecutionRead) (ReadDecision, error) {
	if execution.DecodeError != nil {
		if legacyTaskTerminal(root.Identity.Status) || agentruntime.TerminalStatus(execution.Identity.Status) {
			return ReadDecision{Identity: RootReadIdentity(root.Identity), Source: ReadMinimal, Legacy: true}, nil
		}
		return ReadDecision{}, kernel.NotFound("Agent 运行不存在")
	}
	if root.Identity.ID != agentruntime.ExecutionID(userID, execution.Request.IdempotencyKey) || root.Identity.CanvasID != execution.Request.CanvasID {
		return ReadDecision{}, kernel.NotFound("Agent 运行不存在")
	}
	return ReadDecision{Identity: RootReadIdentity(root.Identity), Source: ReadLegacyExecution, Legacy: true}, nil
}

// ReadRun deliberately retries through the execution path after ANY legacy
// failure, matching the old migration policy rather than just missing-task errors.
func ReadRun(port RunReadPort, userID, id string) (ReadDecision, error) {
	if unavailableReadPort(port) {
		return ReadDecision{}, ErrUnavailable
	}
	if decision, err := ReadLegacyRun(port, userID, id); err == nil {
		return decision, nil
	}
	execution, err := port.Execution(userID, id)
	if err != nil {
		return ReadDecision{}, readError(port, err)
	}
	if execution.DecodeError != nil {
		if agentruntime.TerminalStatus(execution.Identity.Status) {
			identity := execution.Identity
			identity.Model = ""
			return ReadDecision{Identity: identity, Source: ReadMinimal}, nil
		}
		return ReadDecision{}, kernel.NotFound("Agent 运行不存在")
	}
	if execution.Identity.ID != agentruntime.ExecutionID(userID, execution.Request.IdempotencyKey) {
		return ReadDecision{}, kernel.NotFound("Agent 运行不存在")
	}
	identity := execution.Identity
	identity.Model = execution.Request.Model
	return ReadDecision{Identity: identity, Source: ReadExecution}, nil
}

// EnsureReadableExecution never reconstructs an existing durable execution,
// including a terminal one with a damaged or compacted checkpoint.
func EnsureReadableExecution(hasRoot bool, lookup func() error, missing func(error) bool, seed func() error) error {
	if lookup == nil || missing == nil || seed == nil {
		return ErrUnavailable
	}
	err := lookup()
	if err == nil {
		return nil
	}
	if !missing(err) {
		return err
	}
	if !hasRoot {
		return kernel.NotFound("Agent 运行不存在")
	}
	return seed()
}
