package runlife

import (
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// SupersededParentMessage is the durable explanation written when a parent run
// cannot be resumed under the current execution contract.
const SupersededParentMessage = "本轮使用旧版执行合同，已归档；请在新一轮继续对话"

// ParentRunFacts are the view facts needed to decide whether a new turn may
// continue an existing run.
type ParentRunFacts struct {
	Status         string
	CleanupPending bool
}

// ParentPorts keeps continuation policy here while domain snapshots, mount
// reads and history assembly stay with their owners.
type ParentPorts struct {
	Validate   func() error
	Superseded func() bool
	Run        func() (ParentRunFacts, error)
	Archive    func() error
	Execution  func() (*model.CloudAgentExecution, error)
	Decode     func(*model.CloudAgentExecution) error
	Mount      func(*model.CloudAgentExecution) error
	Inherit    func() error
	History    func() error
}

// InheritParent owns the creation-time parent sequence: validate scope and
// definition, read the run view, supersede or require a finished parent, then
// decode, validate the skill mount and assemble inherited turn facts.
func InheritParent(p ParentPorts) error {
	if p.Validate == nil || p.Superseded == nil || p.Run == nil || p.Archive == nil ||
		p.Execution == nil || p.Decode == nil || p.Mount == nil || p.Inherit == nil || p.History == nil {
		return ErrUnavailable
	}
	if err := p.Validate(); err != nil {
		return err
	}
	superseded := p.Superseded()
	facts, err := p.Run()
	if err != nil {
		return err
	}
	if superseded {
		if err := p.Archive(); err != nil {
			return err
		}
	} else if err := ValidateParentFinished(facts.Status, facts.CleanupPending); err != nil {
		return err
	}
	execution, err := p.Execution()
	if err != nil {
		return err
	}
	if err := p.Decode(execution); err != nil {
		return kernel.WrapAppError(409, "上一轮 Agent 历史记录不完整，无法继续对话；请新建对话", err)
	}
	if err := p.Mount(execution); err != nil {
		return err
	}
	if err := p.Inherit(); err != nil {
		return err
	}
	return p.History()
}

// ArchiveSupersededParent stops a non-terminal parent before the replacement
// turn is admitted. A terminal parent is already archived.
func ArchiveSupersededParent(execution *model.CloudAgentExecution, terminal bool, terminate func() error) (archived bool, err error) {
	if execution == nil || terminate == nil {
		return false, ErrUnavailable
	}
	if terminal {
		return false, nil
	}
	if err := terminate(); err != nil {
		return false, err
	}
	return true, nil
}
