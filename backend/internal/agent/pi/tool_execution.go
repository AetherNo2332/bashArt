package pi

import "yingce/backend/internal/kernel"

type ToolBatchPort interface {
	Open() (bool, error)
	NormalizeTaskID() bool
	Replayed() bool
	LegacyReplay() bool
	BindLegacy() error
	Busy() bool
	Admit() (string, error)
	Install(string) error
	Save() error
}

func SubmitToolBatch(port ToolBatchPort) error {
	if missingPort(port) {
		return ErrRuntimeUnavailable
	}
	opened, err := port.Open()
	if err != nil || !opened {
		return err
	}
	if !port.NormalizeTaskID() {
		return kernel.BadAuthRequest("Pi 工具调用批次缺少模型步骤 ID")
	}
	if port.Replayed() {
		return nil
	}
	if port.LegacyReplay() {
		if err := port.BindLegacy(); err != nil {
			return err
		}
		return port.Save()
	}
	if port.Busy() {
		return kernel.Forbidden("Agent 尚有未完成的模型或工具步骤")
	}
	text, err := port.Admit()
	if err != nil {
		return err
	}
	if err := port.Install(text); err != nil {
		return err
	}
	return port.Save()
}
