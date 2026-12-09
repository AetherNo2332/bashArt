package runops

import (
	"encoding/json"
	"fmt"
	agentprewarm "yingce/backend/internal/agent/prewarm"
	"yingce/backend/internal/agent/sessionprewarm"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvascommand"
	"yingce/backend/internal/canvascommand/facade"
)

// PrewarmCompiler uses the same compiler/catalog as the production canvas facade.
type PrewarmCompiler struct{}
type prewarmCatalog struct{}

func (prewarmCatalog) Compile(command string) ([]canvascommand.CompiledStep, error) {
	return canvasruntime.Compile(command)
}
func (prewarmCatalog) Known(name string) bool       { return agentadapter.Known(name) }
func (prewarmCatalog) Sensitive(name string) bool   { return agentadapter.Sensitive(name) }
func (prewarmCatalog) Destructive(name string) bool { return agentadapter.Destructive(name) }
func (prewarmCatalog) ReadNames() []string          { return agentadapter.Names(false) }
func (prewarmCatalog) Action(name string) string    { return agentadapter.Action(name) }

func CompilePrewarm(source string) (*Program, error) {
	raw, err := json.Marshal(struct {
		Command string `json:"command"`
	}{source})
	if err != nil {
		return nil, err
	}
	call := canvasruntime.Call{ID: "prewarm"}
	call.Function.Name, call.Function.Arguments = "canvas", string(raw)
	catalog := prewarmCatalog{}
	return Compile(facade.New(facade.Container{Compiler: catalog, Catalog: catalog}), call)
}

func ValidatePrewarmProgram(source string) error {
	return canvasruntime.ValidatePrewarmProgram(source, func(source string) ([]canvasruntime.PrewarmOp, error) {
		compiled, err := CompilePrewarm(source)
		if err != nil {
			return nil, err
		}
		ops := make([]canvasruntime.PrewarmOp, len(compiled.Ops))
		for index, op := range compiled.Ops {
			ops[index] = canvasruntime.PrewarmOp{Step: op.Step, Write: op.Write}
		}
		return ops, nil
	})
}

func (PrewarmCompiler) Item(source string) (agentprewarm.Tool, error) {
	return canvasruntime.CloudAgentPrewarmProgramItem(source)
}
func (PrewarmCompiler) Validate(source string) error { return ValidatePrewarmProgram(source) }
func (PrewarmCompiler) ReadsNode(source, id string) bool {
	return canvasruntime.CloudAgentPrewarmProgramReadsNode(source, id)
}
func (PrewarmCompiler) SerializationFailure() error {
	return canvasruntime.CloudAgentPrewarmProgramSerializationFailure()
}
func (PrewarmCompiler) BudgetFailure() error {
	return canvasruntime.CloudAgentPrewarmProgramBudgetFailure(sessionprewarm.ResultBudget)
}

func CompileReadPrewarm(call canvasruntime.Call) (*Program, error) {
	// Preserve the canonical compiler's name validation and call identity.
	catalog := prewarmCatalog{}
	program, err := Compile(facade.New(facade.Container{Compiler: catalog, Catalog: catalog}), call)
	if err != nil {
		return nil, err
	}
	if writes := WriteOps(program.Ops); len(writes) > 0 {
		return nil, canvasruntime.CanvasShellError("invalid_value", fmt.Sprintf("%s 是写命令，不能走预执行通道；预执行必须零副作用", writes[0].Step.Name))
	}
	return program, nil
}

func PrewarmFailure(source string, outcomes []OpOutcome, err error) error {
	projected := make([]canvasruntime.PrewarmOutcome, len(outcomes))
	for i, item := range outcomes {
		projected[i] = canvasruntime.PrewarmOutcome{Source: item.Op.Step.Source, Err: item.Err, Skipped: item.Skipped}
	}
	return canvasruntime.CloudAgentPrewarmProgramFailure(source, projected, err)
}
