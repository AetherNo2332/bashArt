package pi

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"yingce/backend/internal/kernel"
)

var ErrOwnerUnavailable = errors.New("Pi owner dependency unavailable")

type CheckpointRecord struct {
	Sequence int
	Message  json.RawMessage
}

// CheckpointCommitPorts are borrowed from one active run CAS transaction.
// No callback may open a separate transaction or publish before it commits.
type CheckpointCommitPorts struct {
	Apply                    func() error
	AcknowledgeInterjections func() error
	Save                     func() error
	AppendTranscript         func()
	Publish                  func() error
	AppendSession            func() error
	DeliveredInterjections   func() ([]string, error)
}

func CommitMessage(input MessageCheckpoint, records []CheckpointRecord, p CheckpointCommitPorts) error {
	if p.Apply == nil || p.AcknowledgeInterjections == nil || p.Save == nil || p.AppendTranscript == nil || p.Publish == nil || p.AppendSession == nil || p.DeliveredInterjections == nil {
		return ErrOwnerUnavailable
	}
	for _, record := range records {
		if record.Sequence == input.Sequence {
			var oldValue, newValue any
			_ = json.Unmarshal(record.Message, &oldValue)
			_ = json.Unmarshal(input.Message, &newValue)
			if !reflect.DeepEqual(oldValue, newValue) {
				return kernel.Forbidden("Pi 消息检查点冲突")
			}
			if len(input.InterjectionIDs) > 0 {
				delivered, err := p.DeliveredInterjections()
				if err != nil {
					return err
				}
				for _, id := range input.InterjectionIDs {
					if !slices.Contains(delivered, id) {
						return kernel.Forbidden("Pi 插话检查点冲突")
					}
				}
			}
			return p.AppendSession()
		}
	}
	if input.Sequence != len(records)+1 {
		return kernel.Forbidden("Pi 消息检查点序号不连续")
	}
	if err := p.Apply(); err != nil {
		return err
	}
	if err := p.AcknowledgeInterjections(); err != nil {
		return err
	}
	if err := p.Save(); err != nil {
		return err
	}
	p.AppendTranscript()
	if err := p.Publish(); err != nil {
		return err
	}
	return p.AppendSession()
}

type InterjectionDelivery struct{ ID, Text, Content, Source string }

func AcknowledgeInterjections(ids []string, content json.RawMessage, pending []InterjectionDelivery) ([]InterjectionDelivery, []InterjectionDelivery, error) {
	var value any
	if err := json.Unmarshal(content, &value); err != nil {
		return nil, nil, err
	}
	text := AssistantText(value)
	requested := make(map[string]bool, len(ids))
	for _, id := range ids {
		found := false
		for _, item := range pending {
			if item.ID == id && strings.Contains(text, item.Content) {
				found = true
				break
			}
		}
		if !found {
			return nil, nil, kernel.Forbidden("Pi 用户消息与待送插话不匹配")
		}
		requested[id] = true
	}
	remaining, delivered := []InterjectionDelivery{}, []InterjectionDelivery{}
	for _, item := range pending {
		if requested[item.ID] {
			delivered = append(delivered, item)
		} else {
			remaining = append(remaining, item)
		}
	}
	return remaining, delivered, nil
}

type CheckpointEvent struct {
	Kind    string
	Payload json.RawMessage
}

func CheckpointEvents(input MessageCheckpoint, runID string, message CheckpointMessage, assistant, reasoning string, publish bool) []CheckpointEvent {
	if message.Role != "assistant" {
		return nil
	}
	id := MessageTaskID(input, runID)
	var events []CheckpointEvent
	if strings.TrimSpace(reasoning) != "" {
		raw, _ := json.Marshal(struct {
			MessageID string `json:"messageId"`
			Text      string `json:"text"`
		}{id + ":reasoning", kernel.TruncateRunes(reasoning, 8000)})
		events = append(events, CheckpointEvent{"reasoning_message", raw})
	}
	if publish && strings.TrimSpace(assistant) != "" {
		raw, _ := json.Marshal(struct {
			MessageID string `json:"messageId"`
			Text      string `json:"text"`
			Final     bool   `json:"final"`
		}{id, assistant, false})
		events = append(events, CheckpointEvent{"assistant_message", raw})
	}
	return events
}
