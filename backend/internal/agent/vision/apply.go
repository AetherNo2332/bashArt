package vision

import (
	"encoding/json"
	"errors"
	"fmt"
)

// ErrProjectionHostUnavailable reports a non-empty projection without host
// operations. Hosts supply them because only they own the concrete transcript
// value types.
var ErrProjectionHostUnavailable = errors.New("vision message projection host unavailable")

// TranscriptHost adapts a host transcript's message container to positional
// projection edits. M is the host's own message type: field values, parts and
// nested objects stay host-owned and are never re-encoded through JSON.
type TranscriptHost[M any] struct {
	// Clone returns a shallow message copy whose content parts can be mutated
	// without changing the source message. Parts slice elements are shared.
	Clone func(M) M
	// PartCount reports how many content parts a message holds.
	PartCount func(M) int
	// ReplacePart installs one part decoded from the projection content at
	// index. It returns the message to keep in the transcript.
	ReplacePart func(M, int, json.RawMessage) (M, error)
	// DecodeMessage decodes one message appended by the projection.
	DecodeMessage func(json.RawMessage) (M, error)
}

// ApplyProjection applies only the positional edits in projection: replacements
// install host-decoded parts at their indexed positions and appended messages
// are decoded and appended in order. Messages the projection does not name are
// returned as the host's original objects, and invalid positions return an
// error instead of panicking.
func ApplyProjection[M any](messages []M, projection MessageProjection, host TranscriptHost[M]) ([]M, error) {
	if len(projection.Replacements) == 0 && len(projection.AppendMessages) == 0 {
		return messages, nil
	}
	if host.Clone == nil || host.PartCount == nil || host.ReplacePart == nil || host.DecodeMessage == nil {
		return nil, ErrProjectionHostUnavailable
	}
	projected := make([]M, len(messages), len(messages)+len(projection.AppendMessages))
	copy(projected, messages)
	copied := make(map[int]bool, len(projection.Replacements))
	for _, replacement := range projection.Replacements {
		index := replacement.MessageIndex
		if index < 0 || index >= len(messages) {
			return nil, fmt.Errorf("vision replacement message index out of range: %d", index)
		}
		if !copied[index] {
			projected[index] = host.Clone(messages[index])
			copied[index] = true
		}
		part := replacement.PartIndex
		if part < 0 || part >= host.PartCount(projected[index]) {
			return nil, fmt.Errorf("vision replacement part index out of range: %d:%d", index, part)
		}
		next, err := host.ReplacePart(projected[index], part, replacement.Content)
		if err != nil {
			return nil, fmt.Errorf("vision replacement %d:%d: %w", index, part, err)
		}
		projected[index] = next
	}
	for _, raw := range projection.AppendMessages {
		message, err := host.DecodeMessage(raw)
		if err != nil {
			return nil, fmt.Errorf("vision appended message: %w", err)
		}
		projected = append(projected, message)
	}
	return projected, nil
}
