package canvasruntime

import (
	"encoding/json"
	"errors"
)

var ErrSessionTaskUnavailable = errors.New("Agent media registration port is not configured")

type Registration struct {
	Prepared    bool
	ApprovalID  string
	ResourceIDs []string
}
type RegistrationPorts struct {
	ReadBefore    func() (json.RawMessage, error)
	Register      func() error
	Emit          func(json.RawMessage) error
	Transfer      func() error
	Attach        func([]string) error
	ClearPrepared func()
}

func RegisterSessionTask(f Registration, p RegistrationPorts) error {
	if p.ReadBefore == nil || p.Register == nil || p.Emit == nil || p.Transfer == nil || p.Attach == nil || p.ClearPrepared == nil {
		return ErrSessionTaskUnavailable
	}
	before, err := p.ReadBefore()
	if err != nil {
		return err
	}
	if err := p.Register(); err != nil {
		return err
	}
	if err := p.Emit(before); err != nil {
		return err
	}
	if f.Prepared {
		if f.ApprovalID != "" {
			err = p.Transfer()
		} else {
			err = p.Attach(f.ResourceIDs)
		}
		if err != nil {
			return err
		}
	}
	p.ClearPrepared()
	return nil
}

type PreparedChoice[P any] struct {
	Prepared   *P
	ApprovalID string
}

func ChoosePrepared[P any](direct, approved *P, approvalID string) (PreparedChoice[P], bool) {
	if direct != nil {
		return PreparedChoice[P]{Prepared: direct}, true
	}
	if approved != nil {
		return PreparedChoice[P]{Prepared: approved, ApprovalID: approvalID}, true
	}
	return PreparedChoice[P]{}, false
}

// PreparedReferenceFields are the only fields replaced by leased references.
func PreparedReferenceFields() []string {
	return []string{"referenceImages", "referenceVideos", "referenceAudios"}
}
