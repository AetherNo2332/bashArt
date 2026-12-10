// Package sessionevent owns durable checkpoint, journal and transcript encoding.
package sessionevent

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"yingce/backend/internal/agent/capability"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/model"
)

const StateHardLimitBytes = 512 << 10
const DeltaLimit = 500
const CanonicalKind = "canonical"
const HistoryKind = "history"
const PiKind = "pi"
const CompactionKind = "pi_compaction"

var ErrCheckpoint = errors.New("invalid Agent checkpoint")

type Event[T any] struct {
	EventID   string    `json:"eventId"`
	RunID     string    `json:"runId"`
	Seq       int       `json:"seq"`
	Type      string    `json:"type"`
	Payload   T         `json:"payload"`
	CreatedAt time.Time `json:"createdAt"`
}

type SaveInput struct {
	Checkpoint  json.RawMessage
	EventBase   int
	Events      []Event[json.RawMessage]
	Canonical   []json.RawMessage
	History     []json.RawMessage
	Preparation *agentcontext.FrozenPreparation
}
type Encoded struct {
	StateJSON  string
	Journal    []model.CloudAgentEventRecord
	Transcript []model.CloudAgentMessageRecord
	EventCount int
}

// Encode stages every fallible encode before the host publishes row indexes.
// Existing Pi rows retain identity and ordering, and journal windows keep their
// absolute sequence watermark. The host still commits this row under its CAS.
func Encode(run *model.CloudAgentExecution, input SaveInput) (Encoded, error) {
	if run == nil {
		return Encoded{}, errors.New("Agent runtime state is missing")
	}
	if !json.Valid(input.Checkpoint) {
		return Encoded{}, fmt.Errorf("%w: invalid state JSON", ErrCheckpoint)
	}
	if len(input.Checkpoint) > StateHardLimitBytes {
		return Encoded{}, fmt.Errorf("%w: Agent 状态超过 512KB 上限", ErrCheckpoint)
	}
	journal, err := EncodeJournal(run, input.Events, input.EventBase)
	if err != nil {
		return Encoded{}, err
	}
	transcript, err := EncodeTranscript(run, input.Canonical, input.History, input.Preparation)
	if err != nil {
		return Encoded{}, err
	}
	return Encoded{StateJSON: string(input.Checkpoint), Journal: journal, Transcript: transcript, EventCount: input.EventBase + len(input.Events)}, nil
}

func EncodeJournal(run *model.CloudAgentExecution, events []Event[json.RawMessage], base int) ([]model.CloudAgentEventRecord, error) {
	window := make([]agentcontext.JournalEvent, 0, len(events))
	for _, event := range events {
		window = append(window, agentcontext.JournalEvent{RowSequence: event.Seq, Sequence: event.Seq, RunID: event.RunID, EventID: event.EventID})
	}
	if run.ID != "" {
		if err := agentcontext.ValidateJournalSequence(run.ID, base, window); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrCheckpoint, err)
		}
	}
	result := make([]model.CloudAgentEventRecord, 0, len(events))
	for _, event := range events {
		raw, err := json.Marshal(event)
		if err != nil {
			return nil, fmt.Errorf("%w: encode Agent event: %v", ErrCheckpoint, err)
		}
		result = append(result, model.CloudAgentEventRecord{RunID: run.ID, UserID: run.UserID, Sequence: event.Seq, EventJSON: string(raw), CreatedAt: event.CreatedAt})
	}
	return result, nil
}

func EncodeTranscript(run *model.CloudAgentExecution, canonical, history []json.RawMessage, preparation *agentcontext.FrozenPreparation) ([]model.CloudAgentMessageRecord, error) {
	result := make([]model.CloudAgentMessageRecord, 0, len(run.Transcript)+len(canonical)+len(history))
	for _, row := range run.Transcript {
		if row.Kind == PiKind {
			result = append(result, row)
		}
	}
	if preparation != nil {
		if len(preparation.Preparation) == 0 || capability.TextDigest(string(preparation.Preparation)) != preparation.PreparationDigest {
			return nil, errors.New("Pi compaction preparation is missing or changed")
		}
		result = append(result, model.CloudAgentMessageRecord{RunID: run.ID, UserID: run.UserID, Kind: CompactionKind, Sequence: 1, MessageJSON: string(preparation.Preparation)})
	}
	for _, group := range []struct {
		kind, label string
		messages    []json.RawMessage
	}{{CanonicalKind, "message", canonical}, {HistoryKind, "history", history}} {
		for index, raw := range group.messages {
			if !json.Valid(raw) {
				return nil, fmt.Errorf("%w: encode Agent %s: invalid JSON", ErrCheckpoint, group.label)
			}
			result = append(result, model.CloudAgentMessageRecord{RunID: run.ID, UserID: run.UserID, Kind: group.kind, Sequence: index + 1, MessageJSON: string(raw)})
		}
	}
	return result, nil
}

func RestoreJournal(run *model.CloudAgentExecution) ([]Event[json.RawMessage], int, error) {
	events := make([]Event[json.RawMessage], 0, len(run.Journal))
	window := make([]agentcontext.JournalEvent, 0, len(run.Journal))
	for _, row := range run.Journal {
		var event Event[json.RawMessage]
		if err := decodeEvent(row.EventJSON, &event); err != nil {
			return nil, 0, fmt.Errorf("decode Agent event: %w", err)
		}
		identity := agentcontext.JournalEvent{RowSequence: row.Sequence, Sequence: event.Seq, RunID: event.RunID, EventID: event.EventID}
		if err := agentcontext.ValidateJournalEvent(run.ID, identity); err != nil {
			return nil, 0, err
		}
		events = append(events, event)
		window = append(window, identity)
	}
	base, err := agentcontext.JournalWatermark(run.EventCount, window)
	return events, base, err
}

func FromRecord(row model.CloudAgentEventRecord) Event[json.RawMessage] {
	var event Event[json.RawMessage]
	if err := decodeEvent(row.EventJSON, &event); err != nil || event.EventID == "" {
		return Event[json.RawMessage]{EventID: fmt.Sprintf("%s:%d", row.RunID, row.Sequence), RunID: row.RunID, Seq: row.Sequence, Type: "unreadable_event", Payload: json.RawMessage(`{"text":"该事件记录无法解析，请以服务端画布与任务状态为准"}`), CreatedAt: row.CreatedAt}
	}
	if event.RunID == "" {
		event.RunID = row.RunID
	}
	if event.Seq == 0 {
		event.Seq = row.Sequence
	}
	if event.CreatedAt.IsZero() {
		event.CreatedAt = row.CreatedAt
	}
	return event
}

func decodeEvent(raw string, event *Event[json.RawMessage]) error {
	if err := json.Unmarshal([]byte(raw), event); err != nil {
		return err
	}
	var payload map[string]json.RawMessage
	if len(event.Payload) == 0 {
		return nil
	}
	return json.Unmarshal(event.Payload, &payload)
}
