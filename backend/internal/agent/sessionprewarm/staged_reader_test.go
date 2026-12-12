package sessionprewarm

import (
	"encoding/json"
	"errors"
	"testing"
	"yingce/backend/internal/agent/prewarm"
)

type stagedProgramStub struct{}

func (stagedProgramStub) Item(string) (prewarm.Tool, error) { return prewarm.Tool{Tool: "canvas"}, nil }
func (stagedProgramStub) Validate(string) error             { return nil }
func (stagedProgramStub) ReadsNode(string, string) bool     { return false }
func (stagedProgramStub) SerializationFailure() error       { return errors.New("serialization") }
func (stagedProgramStub) BudgetFailure() error              { return errors.New("budget") }

func TestStagedReaderCommitsOnlyAdmittedReceipt(t *testing.T) {
	for _, raw := range []json.RawMessage{json.RawMessage(`{"ok":true}`), json.RawMessage(`invalid`)} {
		t.Run(string(raw), func(t *testing.T) {
			reader := &StagedReader[*int]{Current: new(int), Clone: func(current *int) (*int, error) {
				copy := *current
				return &copy, nil
			}, Execute: func(next *int, _ prewarm.Tool, _ string) (StagedRead, error) {
				*next = 1
				return StagedRead{Result: func() (json.RawMessage, error) { return raw, nil }}, nil
			}, ProjectError: func(error) string { return "safe" }}
			original := reader.Current
			entries, err := Execute(reader, stagedProgramStub{}, "", []prewarm.Tool{{Tool: "read"}}, false)
			if err != nil {
				t.Fatal(err)
			}
			if *original != 0 {
				t.Fatal("staged mutation leaked before admission")
			}
			if json.Valid(raw) {
				if *reader.Current != 1 || len(entries[0].Result) == 0 {
					t.Fatal("admitted receipt did not commit")
				}
			} else if *reader.Current != 0 || entries[0].Error == "" {
				t.Fatal("invalid receipt granted read authority")
			}
		})
	}
}
