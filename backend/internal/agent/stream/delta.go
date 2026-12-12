// Package stream owns bounded run deltas, checkpoint retries and output correction.
package stream

import (
	"errors"
	"reflect"
	"unicode/utf8"
)

var ErrUnavailable = errors.New("Agent stream port unavailable")

type Run struct {
	UserID, ID, Status string
	Revision           int64
}
type Draft struct {
	ActiveTaskID, Status string
	Text                 string
}
type Delta struct {
	Kind, MessageID, Text string
	AppendText            bool
}

// Commit appends the event and updates the draft before saving the checkpoint.
// The caller binds all three operations to the same CAS transaction.
func (delta Delta) Commit(draft *string, emit func(Delta), save func() error) error {
	if delta.Text == "" {
		return nil
	}
	emit(delta)
	if delta.AppendText {
		*draft += delta.Text
	}
	return save()
}

// Update binds the callback to the run's current CAS transaction. Its codec
// publishes the delta only when the callback and checkpoint save succeed.
type Port interface {
	ActiveRun(userID, taskID string) (Run, error)
	Update(Run, func(Draft) Delta) error
	Missing(error) bool
	Conflict(error) bool
	ConflictError() error
}

func Append(port Port, userID, taskID, kind, text string) error {
	if text == "" {
		return nil
	}
	if port == nil || nilPort(port) {
		return ErrUnavailable
	}
	for attempt := 0; attempt < 3; attempt++ {
		run, err := port.ActiveRun(userID, taskID)
		if port.Missing(err) {
			return nil
		}
		if err != nil {
			return err
		}
		err = port.Update(run, func(draft Draft) Delta {
			return Plan(run, draft, taskID, kind, text)
		})
		if port.Conflict(err) {
			continue
		}
		return err
	}
	return port.ConflictError()
}

func Plan(run Run, draft Draft, taskID, kind, text string) Delta {
	if draft.ActiveTaskID != taskID || (draft.Status != "running" && draft.Status != "queued") {
		return Delta{}
	}
	if kind == "assistant_delta" {
		remaining := 32000 - len(draft.Text)
		if remaining <= 0 {
			return Delta{}
		}
		if len(text) > remaining {
			text = text[:remaining]
			for !utf8.ValidString(text) {
				text = text[:len(text)-1]
			}
		}
	}
	if text == "" {
		return Delta{}
	}
	messageID := taskID
	if kind == "reasoning_delta" {
		messageID += ":reasoning"
	}
	return Delta{Kind: kind, MessageID: messageID, Text: text, AppendText: kind == "assistant_delta"}
}
func nilPort(port Port) bool {
	value := reflect.ValueOf(port)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	}
	return false
}
