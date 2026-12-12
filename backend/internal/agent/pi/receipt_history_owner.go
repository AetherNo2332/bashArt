package pi

import (
	"encoding/json"
	"reflect"
)

// The host validates ownership and conversation binding before returning a
// historical run. The owner never loads or reconstructs a business runtime.
type HistoricalFinishCall struct {
	ID, Name, Arguments string
	Receipt             *HistoricalToolReceipt
}
type HistoricalFinishState struct {
	AssistantEntryID string
	Calls            []HistoricalFinishCall
}
type HistoricalFinishReader interface {
	HistoricalFinish(string) (*HistoricalFinishState, error)
}

func RecoverHistoricalFinishReceipts(currentID string, entries []SessionEntry, host HistoricalFinishReader) ([]HistoricalToolReceipt, error) {
	if historicalReaderUnavailable(host) {
		return nil, ErrOwnerUnavailable
	}
	result := []HistoricalToolReceipt{}
	states := map[string]*HistoricalFinishState{}
	missing := MissingHistoricalFinishCalls(entries)
	for _, entry := range entries {
		if entry.RunID == currentID {
			continue
		}
		var envelope struct {
			ID      string `json:"id"`
			Type    string `json:"type"`
			Message struct {
				Role      string `json:"role"`
				Timestamp int64  `json:"timestamp"`
				Content   []struct {
					Type      string          `json:"type"`
					ID        string          `json:"id"`
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				} `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(entry.Entry, &envelope) != nil || envelope.Type != "message" || envelope.Message.Role != "assistant" {
			continue
		}
		for _, part := range envelope.Message.Content {
			if part.Type != "toolCall" || part.Name != "finish_run" || !missing[entry.RunID+"\x00"+envelope.ID+"\x00"+part.ID] {
				continue
			}
			previous, loaded := states[entry.RunID]
			if !loaded {
				var err error
				previous, err = host.HistoricalFinish(entry.RunID)
				if err != nil {
					return nil, err
				}
				states[entry.RunID] = previous
			}
			if previous == nil || previous.AssistantEntryID == "" || envelope.ID != previous.AssistantEntryID {
				continue
			}
			result = append(result, matchingFinishReceipts(previous, entry.RunID, envelope.ID, envelope.Message.Timestamp, part.ID, part.Arguments)...)
		}
	}
	return result, nil
}

func historicalReaderUnavailable(host HistoricalFinishReader) bool {
	if host == nil {
		return true
	}
	value := reflect.ValueOf(host)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	}
	return false
}

func matchingFinishReceipts(previous *HistoricalFinishState, runID, entryID string, timestamp int64, callID string, arguments json.RawMessage) []HistoricalToolReceipt {
	var result []HistoricalToolReceipt
	for _, call := range previous.Calls {
		if call.ID != callID || call.Name != "finish_run" || !FinishArgumentsEquivalent(call.Arguments, arguments) || call.Receipt == nil {
			continue
		}
		result = append(result, HistoricalToolReceipt{RunID: runID, AssistantEntryID: entryID, AssistantTimestamp: timestamp, CallID: callID, Result: call.Receipt.Result, IsError: call.Receipt.IsError})
	}
	return result
}
