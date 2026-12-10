package runlife

import (
	"encoding/json"
	"fmt"
	"yingce/backend/internal/agent/capability"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
)

// FreezePorts mutates only the caller's single draft through bounded owner
// operations. No checkpoint or aggregate host is copied into this package.
type FreezePorts struct {
	History           []generation.TextMessage
	SetHistory        func([]generation.TextMessage)
	FreezeAnchor      func() error
	Features          func() error
	Workspace         func() error
	Preset            func() error
	ValidatePrewarm   func() error
	Context           func() error
	Search            func() error
	Directory         func() error
	AdmitPrewarm      func() error
	ModelTools        func() error
	DirectoryIdentity func() error
	Summary           func() error
}

func FreezeInputs(p FreezePorts) error {
	if !p.ready() {
		return ErrUnavailable
	}
	history := agentcontext.TrimCloudAgentTextHistory(p.History, agentcontext.HistoryKeepRounds, agentcontext.HistoryMaxBytes)
	p.SetHistory(history)
	encoded, err := json.Marshal(history)
	if err != nil {
		return err
	}
	if len(encoded) > 192<<10 {
		return kernel.BadAuthRequest("对话上下文超过 192KB 安全上限，请新建对话")
	}
	if err := p.FreezeAnchor(); err != nil {
		return fmt.Errorf("freeze anchor: %w", err)
	}
	if err := p.Features(); err != nil {
		return err
	}
	if err := p.Workspace(); err != nil {
		return err
	}
	if err := p.Preset(); err != nil {
		return err
	}
	if err := p.ValidatePrewarm(); err != nil {
		return err
	}
	if err := p.Context(); err != nil {
		return fmt.Errorf("freeze context snapshot: %w", err)
	}
	if err := p.Search(); err != nil {
		return err
	}
	if err := p.Directory(); err != nil {
		return err
	}
	if err := p.AdmitPrewarm(); err != nil {
		return err
	}
	if err := p.ModelTools(); err != nil {
		return fmt.Errorf("freeze model tools: %w", err)
	}
	if err := p.DirectoryIdentity(); err != nil {
		failure := capability.NewConfigurationError("无法冻结工具目录", "")
		if appErr, ok := failure.(*kernel.AppError); ok {
			appErr.Cause = err
		}
		return failure
	}
	return p.Summary()
}
func (p FreezePorts) ready() bool {
	return p.SetHistory != nil && p.FreezeAnchor != nil && p.Features != nil && p.Workspace != nil && p.Preset != nil && p.ValidatePrewarm != nil && p.Context != nil && p.Search != nil && p.Directory != nil && p.AdmitPrewarm != nil && p.ModelTools != nil && p.DirectoryIdentity != nil && p.Summary != nil
}

type WorkspaceFreezePorts struct {
	HasPrepared      bool
	RequireWorkspace bool
	Reuse            func() error
	FreezeWorkspace  func() error
	SelectSkills     func() error
	FreezeSkills     func() error
}

func FreezeWorkspace(p WorkspaceFreezePorts) error {
	if p.Reuse == nil || p.FreezeWorkspace == nil || p.SelectSkills == nil || p.FreezeSkills == nil {
		return ErrUnavailable
	}
	if p.HasPrepared {
		return p.Reuse()
	}
	if p.RequireWorkspace {
		if err := p.FreezeWorkspace(); err != nil {
			return fmt.Errorf("workspace snapshot: %w", err)
		}
	}
	if err := p.SelectSkills(); err != nil {
		return fmt.Errorf("skill selection: %w", err)
	}
	if err := p.FreezeSkills(); err != nil {
		return fmt.Errorf("skill snapshots: %w", err)
	}
	return nil
}

func FreezeDirectory(snapshot capability.Snapshot, tools []json.RawMessage) (capability.Snapshot, error) {
	snapshot.DirectoryVersion = capability.DirectoryVersion
	hash, err := capability.DirectoryHash(snapshot, tools)
	snapshot.DirectoryHash = hash
	return snapshot, err
}
