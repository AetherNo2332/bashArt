package pi

import (
	agentskill "yingce/backend/internal/agent/skill"
	"yingce/backend/internal/kernel"
)

type SnapshotSkillRecoveryPorts struct {
	Read      func() ([]agentskill.NativeSnapshot, error)
	Permanent func(error) bool
	Fail      func(string) error
	Cleanup   func() error
}

// SnapshotNativeSkills prevents a permanently lost frozen skill from leaving a
// claimed run retrying forever. Cleanup follows the persisted failure; transient
// errors preserve their identity and do not terminate the run.
func SnapshotNativeSkills(native bool, p SnapshotSkillRecoveryPorts) ([]agentskill.NativeSnapshot, error) {
	if !native {
		return nil, nil
	}
	if p.Read == nil || p.Permanent == nil || p.Fail == nil || p.Cleanup == nil {
		return nil, ErrOwnerUnavailable
	}
	snapshots, err := p.Read()
	if err == nil {
		return snapshots, nil
	}
	if !p.Permanent(err) {
		return nil, err
	}
	message := "本轮固定的技能快照已不可用，请重新选择技能后发起新一轮"
	if err := p.Fail(message); err != nil {
		return nil, err
	}
	if err := p.Cleanup(); err != nil {
		return nil, err
	}
	return nil, kernel.BadAuthRequest(message)
}
