package context

import (
	"encoding/json"
	"errors"
	"testing"
)

type frameObservationStub struct {
	observation TaskObservation
	err         error
	userID      string
}

func (s *frameObservationStub) ObserveTask(userID, taskID string) (TaskObservation, error) {
	s.userID = userID
	return s.observation, s.err
}

func TestBuildModelFrameRejectsTaskOutsideScope(t *testing.T) {
	port := &frameObservationStub{observation: TaskObservation{Found: true, ProjectID: "other"}}
	_, err := BuildModelFrame(port, ModelFrameInput{Envelope: json.RawMessage(`{"messages":[]}`),
		TaskFrame: TaskFrameFacts{UserID: "actor", ScopeID: "scope", TaskIDs: []string{"task"}}, MaxInputTokens: 10000})
	if err == nil || port.userID != "actor" {
		t.Fatalf("scope accepted or actor lost: err=%v user=%q", err, port.userID)
	}
}

func TestBuildModelFramePropagatesObservationFailure(t *testing.T) {
	want := errors.New("unavailable")
	_, err := BuildModelFrame(&frameObservationStub{err: want}, ModelFrameInput{Envelope: json.RawMessage(`{"messages":[]}`),
		TaskFrame: TaskFrameFacts{TaskIDs: []string{"task"}}, MaxInputTokens: 10000})
	if !errors.Is(err, want) {
		t.Fatalf("err = %v", err)
	}
}

func TestBuildModelFrameRetainsOpaqueProtocolFields(t *testing.T) {
	result, err := BuildModelFrame(&frameObservationStub{}, ModelFrameInput{
		Envelope: json.RawMessage(`{"messages":[{"role":"user","content":"goal","providerField":17}],"tools":[],"systemPrompt":"policy","unknown":true}`), MaxInputTokens: 10000,
	})
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		Unknown  bool `json:"unknown"`
		Messages []struct {
			ProviderField int    `json:"providerField"`
			Source        string `json:"agentContextSource"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(result.Envelope, &envelope); err != nil {
		t.Fatal(err)
	}
	if !envelope.Unknown || len(envelope.Messages) != 2 || envelope.Messages[0].ProviderField != 17 || envelope.Messages[1].Source != "runtime" {
		t.Fatalf("envelope = %s", result.Envelope)
	}
}
