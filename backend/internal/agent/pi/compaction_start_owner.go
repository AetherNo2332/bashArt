package pi

import (
	"encoding/json"
	"errors"
)

type CompactionStartFacts struct {
	RunID, OperationID, ActiveOperation string
	Session                             CompactionSession
	Count, Limit                        int
	HasActive                           bool
	Existing                            *CompactionCommitEntry
}

// All writes use the host's original run revision. Start never opens its own
// transaction and never reconstructs a canonical request.
type CompactionStartPorts struct {
	Prepare func() error
	Save    func() error
	View    func() (*CompactionView, error)
}

func BeginCompaction(input CompactionStart, f CompactionStartFacts, p CompactionStartPorts) (*CompactionView, error) {
	if p.Prepare == nil || p.Save == nil || p.View == nil {
		return nil, ErrOwnerUnavailable
	}
	if err := ValidateCompactionStart(input); err != nil {
		return nil, err
	}
	if f.Existing != nil {
		return CompactionViewFromEntry(*f.Existing, f.Session.Revision), nil
	}
	inProgress, err := CompactionStartGate(f.Session, f.RunID, f.OperationID, f.ActiveOperation, f.HasActive, f.Count, f.Limit, input)
	if err != nil {
		return nil, err
	}
	if !inProgress {
		if err := p.Prepare(); err != nil {
			return nil, err
		}
		if err := p.Save(); err != nil {
			return nil, err
		}
	}
	return p.View()
}

// PrepareNativeStart deliberately treats invalid optional preparation as an
// advisory fallback. Infrastructure errors are still returned by the host's
// branch and session reads before this policy is invoked.
func PrepareNativeStart(raw json.RawMessage, prepare func() (*NativeCompaction, error)) (*NativeCompaction, string, error) {
	if len(raw) == 0 {
		return nil, "preparation_unavailable", nil
	}
	if prepare == nil {
		return nil, "", ErrOwnerUnavailable
	}
	native, err := prepare()
	if err == nil {
		return native, "", nil
	}
	if errors.Is(err, ErrPreparationTooLarge) {
		return nil, "preparation_too_large", nil
	}
	return nil, "preparation_invalid", nil
}

type CompactionRequestedEvent struct {
	Kind             string `json:"kind"`
	Reason           string `json:"reason"`
	SourceBytes      int    `json:"sourceBytes"`
	Turns            int    `json:"turns"`
	OperationID      string `json:"operationId"`
	SourceDigest     string `json:"sourceDigest"`
	PiReason         string `json:"piReason"`
	WillRetry        bool   `json:"willRetry"`
	Engine           string `json:"engine"`
	RetainedMessages int    `json:"retainedMessages"`
	NativeFallback   string `json:"nativeFallback,omitempty"`
}

func CompactionRequested(input CompactionStart, operationID, digest string, sourceBytes, turns, retained int, native bool, fallback string) CompactionRequestedEvent {
	engine := "fallback"
	if native {
		engine = "pi-native"
	}
	return CompactionRequestedEvent{Kind: "semantic_compaction", Reason: input.Reason, SourceBytes: sourceBytes, Turns: turns,
		OperationID: operationID, SourceDigest: digest, PiReason: input.Reason, WillRetry: input.WillRetry,
		Engine: engine, RetainedMessages: retained, NativeFallback: fallback}
}
