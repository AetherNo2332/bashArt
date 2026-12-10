package bootstrap

import (
	"encoding/json"
	"testing"
	"yingce/backend/internal/agent/pi"
)

func piCanonicalRawForTest(t *testing.T, canonical canonicalAgentRequest) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(canonical)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func piModelRequestForTest(t *testing.T, request piModelStepRequest) PiModelStepRequest {
	t.Helper()
	return PiModelStepRequest{Canonical: piCanonicalRawForTest(t, request.Canonical), HarnessHash: request.HarnessHash, Harness: request.Harness, Sections: request.Sections}
}

func piCallsForTest(calls []cloudAgentCall) []pi.WorkerCall {
	if calls == nil {
		return nil
	}
	result := make([]pi.WorkerCall, len(calls))
	for index, call := range calls {
		result[index].ID, result[index].Type, result[index].ThoughtSignature = call.ID, call.Type, call.ThoughtSignature
		result[index].Function.Name, result[index].Function.Arguments = call.Function.Name, call.Function.Arguments
	}
	return result
}

// Tests keep the shared canonical codec for arranging messages, then exercise
// the same Raw request boundary as the HTTP worker protocol.
func (s *Host) piModelStepFixture(userID, runID, owner string, request piModelStepRequest) (*PiModelStepView, error) {
	wire, err := encodePiModelStepRequest(request)
	if err != nil {
		return nil, err
	}
	return s.PiModelStep(userID, runID, owner, wire)
}

func (s *Host) piModelPreflightFixture(userID, runID, owner string, request piModelStepRequest) (*PiModelStepView, error) {
	wire, err := encodePiModelStepRequest(request)
	if err != nil {
		return nil, err
	}
	return s.PiModelPreflight(userID, runID, owner, wire)
}

func (s *Host) piToolBatchFixture(userID, runID, owner string, request piToolBatchRequest) error {
	return s.PiToolBatch(userID, runID, owner, PiToolBatchRequest{TaskID: request.TaskID, Calls: piWorkerCalls(request.Calls)})
}

func verifyPiSystemPromptSectionsFixture(request piModelStepRequest) error {
	wire, err := encodePiModelStepRequest(request)
	if err != nil {
		return err
	}
	return verifyPiSystemPromptSections(wire)
}

func TestPiRawCanonicalPreservesStrictWorkerDecode(t *testing.T) {
	_, err := decodePiModelStepRequest(PiModelStepRequest{Canonical: json.RawMessage(`{"unexpectedCanonicalField":true}`)})
	if err == nil {
		t.Fatal("Raw canonical bypassed the prior unknown-field check")
	}
}

func TestPiRawCanonicalRetainsMessagePayload(t *testing.T) {
	request, err := decodePiModelStepRequest(PiModelStepRequest{Canonical: json.RawMessage(`{"messages":[{"role":"user","content":[{"type":"text","text":"你好"}]}]}`)})
	if err != nil {
		t.Fatal(err)
	}
	wire, err := encodePiModelStepRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	var canonical canonicalAgentRequest
	if err := json.Unmarshal(wire.Canonical, &canonical); err != nil {
		t.Fatal(err)
	}
	if len(canonical.Messages) != 1 || canonical.Messages[0]["role"] != "user" {
		t.Fatal("message lost at the Raw boundary")
	}
}
