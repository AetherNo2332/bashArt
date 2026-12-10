package context

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"yingce/backend/internal/generation"
)

type TranscriptRecord struct {
	Kind        string
	Sequence    int
	MessageJSON string
}
type FrozenPreparation struct {
	Preparation       json.RawMessage
	PreparationDigest string
}
type RestoredMessages struct {
	Canonical []json.RawMessage
	History   []generation.TextMessage
}

func transcriptDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
func RestoreMessages(records []TranscriptRecord, preparation *FrozenPreparation) (RestoredMessages, error) {
	canonical := make([]json.RawMessage, 0, len(records))
	history := make([]generation.TextMessage, 0, len(records))
	piCount := 0
	for _, record := range records {
		switch record.Kind {
		case "canonical":
			var message map[string]any
			if err := json.Unmarshal([]byte(record.MessageJSON), &message); err != nil {
				return RestoredMessages{}, fmt.Errorf("decode Agent message: %w", err)
			}
			if record.Sequence != len(canonical)+1 {
				return RestoredMessages{}, errors.New("Agent message sequence is incomplete")
			}
			canonical = append(canonical, json.RawMessage(record.MessageJSON))
		case "history":
			var message generation.TextMessage
			if err := json.Unmarshal([]byte(record.MessageJSON), &message); err != nil {
				return RestoredMessages{}, fmt.Errorf("decode Agent history: %w", err)
			}
			if record.Sequence != len(history)+1 {
				return RestoredMessages{}, errors.New("Agent history sequence is incomplete")
			}
			history = append(history, message)
		case "pi":
			if !json.Valid([]byte(record.MessageJSON)) || record.Sequence != piCount+1 {
				return RestoredMessages{}, errors.New("Pi Agent message sequence is incomplete")
			}
			piCount++
		case "pi_compaction":
			c := preparation
			if c == nil || record.Sequence != 1 || len(c.Preparation) > 0 ||
				!json.Valid([]byte(record.MessageJSON)) || transcriptDigest(record.MessageJSON) != c.PreparationDigest {
				return RestoredMessages{}, errors.New("Pi compaction preparation is invalid")
			}
			c.Preparation = json.RawMessage(record.MessageJSON)
		default:
			return RestoredMessages{}, errors.New("Agent message kind is unsupported")
		}
	}
	return RestoredMessages{Canonical: canonical, History: history}, nil
}
