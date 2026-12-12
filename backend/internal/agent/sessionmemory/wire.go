package sessionmemory

import (
	"encoding/json"

	"yingce/backend/internal/kernel"
)

// UpdateWire carries the exact memory_update tool/event payloads. Every field
// stays raw JSON so this owner never exposes an untyped map.
type UpdateWire struct {
	Event    json.RawMessage
	Capacity json.RawMessage
	Result   json.RawMessage
}

// RunState is the process-local run slice that memory_update mutates. The
// composition adapter keeps the runtime type and event sink on its side.
type RunState interface {
	MemoryRunView() RunView
	SetMemoryWriteCalls(int)
	EmitMemoryUpdated(json.RawMessage) error
}

// ApplyUpdate owns the write-call counter, event ordering and capacity/result
// precedence. The writer still rechecks the live document mode and scoped
// ownership before any durable write.
func ApplyUpdate(writer Writer, state RunState, userID, runID, callID, arguments string) (UpdateWire, error) {
	if state == nil {
		return UpdateWire{}, kernel.BadAuthRequest("当前运行状态无效")
	}
	view := state.MemoryRunView()
	update, err := Update(writer, &view, userID, runID, callID, arguments)
	state.SetMemoryWriteCalls(update.WriteCalls)
	wire, encodeErr := EncodeUpdate(update)
	if encodeErr != nil {
		return UpdateWire{}, encodeErr
	}
	if wire.Event != nil {
		if emitErr := state.EmitMemoryUpdated(wire.Event); emitErr != nil {
			return UpdateWire{}, emitErr
		}
	}
	return wire, err
}

type toolResultWire struct {
	Status     string   `json:"status"`
	Usage      string   `json:"usage"`
	Changes    []Change `json:"changes"`
	Text       string   `json:"text"`
	Duplicates int      `json:"duplicates,omitempty"`
}

type capacityEntryWire struct {
	ID      string `json:"id"`
	Section string `json:"section"`
	Text    string `json:"text"`
}

type capacityResultWire struct {
	Usage    string              `json:"usage"`
	OverBy   int                 `json:"overBy"`
	Entries  []capacityEntryWire `json:"entries"`
	Guidance string              `json:"guidance"`
}

type updatedEventWire struct {
	Status     string   `json:"status"`
	RevisionID string   `json:"revisionId"`
	Summary    string   `json:"summary"`
	Changes    []Change `json:"changes"`
	CharCount  int      `json:"charCount"`
	Capacity   int      `json:"capacity"`
	CallID     string   `json:"callId"`
	Text       string   `json:"text"`
}

// EncodeUpdate projects one update result into the frozen wire shape. It never
// fails for the concrete string/int payloads this package defines.
func EncodeUpdate(update UpdateResult) (UpdateWire, error) {
	wire := UpdateWire{}
	var err error
	if update.Event != nil {
		wire.Event, err = marshalWire(updatedEventWire{
			Status: update.Event.Status, RevisionID: update.Event.RevisionID, Summary: update.Event.Summary,
			Changes: update.Event.Changes, CharCount: update.Event.CharCount, Capacity: update.Event.Capacity,
			CallID: update.Event.CallID, Text: update.Event.Text,
		})
		if err != nil {
			return UpdateWire{}, err
		}
	}
	if update.Capacity != nil {
		entries := make([]capacityEntryWire, 0, len(update.Capacity.Entries))
		for _, entry := range update.Capacity.Entries {
			entries = append(entries, capacityEntryWire{ID: entry.ID, Section: entry.Section, Text: entry.Text})
		}
		wire.Capacity, err = marshalWire(capacityResultWire{
			Usage: update.Capacity.Usage, OverBy: update.Capacity.OverBy,
			Entries: entries, Guidance: update.Capacity.Guidance,
		})
		if err != nil {
			return UpdateWire{}, err
		}
	}
	if update.Result != nil {
		wire.Result, err = marshalWire(toolResultWire{
			Status: update.Result.Status, Usage: update.Result.Usage, Changes: update.Result.Changes,
			Text: update.Result.Text, Duplicates: update.Result.Duplicates,
		})
		if err != nil {
			return UpdateWire{}, err
		}
	}
	return wire, nil
}

func marshalWire(value any) (json.RawMessage, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}
