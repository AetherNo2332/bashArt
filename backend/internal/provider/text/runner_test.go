package text

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/protocol"
)

func TestRunnerPreservesRuntimeInputAndTransportError(t *testing.T) {
	upstream := errors.New("transport failed")
	for _, headers := range [][]outbound.OutboundHeader{nil, {}, {{Name: "X-Custom", Value: "value"}}} {
		config := generation.Config{Headers: headers}
		transport := generation.ReferenceMediaTransport{Image: "inline", Video: "url"}
		config.SetMediaTransport(transport)
		textDelta, reasoningDelta := "", ""
		input := generation.Input{
			Config:           config,
			OnTextDelta:      func(delta string) { textDelta += delta },
			OnReasoningDelta: func(delta string) { reasoningDelta += delta },
		}
		runner := Runner{Host: Host{ExecuteProtocol: func(_ context.Context, got generation.Config, _ protocol.RequestSpec) ([]byte, error) {
			if !reflect.DeepEqual(got.Headers, headers) || got.MediaTransport() != transport {
				t.Fatalf("runtime transport changed: %#v", got)
			}
			return nil, upstream
		}}}
		_, _, err := runner.ExecuteProtocolCreateRequest(context.Background(), input, protocol.RequestSpec{})
		if err != upstream || !errors.Is(err, upstream) {
			t.Fatalf("transport error identity changed: %v", err)
		}
		// The declarative host receives Input directly, including json:"-" callbacks.
		runner.Host.ExecuteCachedAgent = func(_ context.Context, got generation.Input, _ protocol.RequestSpec) ([]byte, error) {
			got.OnTextDelta("text")
			got.OnReasoningDelta("reasoning")
			if got.Config.MediaTransport() != transport || !reflect.DeepEqual(got.Config.Headers, headers) {
				t.Fatal("cached executor lost transport configuration")
			}
			return nil, upstream
		}
		input.AgentRequests = &generation.AgentToolRequests{}
		_, err = runner.RunDeclarativeAgentTask(context.Background(), input, runnerTestAgentAdapter{})
		if err != upstream || textDelta != "text" || reasoningDelta != "reasoning" {
			t.Fatalf("runtime input changed: %q %q %v", textDelta, reasoningDelta, err)
		}
	}
}

type runnerTestAgentAdapter struct{}

func (runnerTestAgentAdapter) BuildAgent(context.Context, protocol.AgentRequestContext) (protocol.RequestSpec, error) {
	return protocol.RequestSpec{}, nil
}

func (runnerTestAgentAdapter) ParseAgent(context.Context, []byte) (protocol.AgentResult, error) {
	return protocol.AgentResult{}, errors.New("unexpected parse after transport failure")
}

func TestRunnerStreamUsageRetryRecreatesParserAndPreservesFinalError(t *testing.T) {
	body := map[string]any{"stream_options": map[string]any{"include_usage": true}}
	spec := protocol.RequestSpec{Body: body}
	final := errors.New("second transport failure")
	requests, parsers := 0, 0
	runner := Runner{Host: Host{ExecuteStream: func(_ context.Context, _ generation.Config, got protocol.RequestSpec, _ func(string, []byte)) ([]byte, string, error) {
		requests++
		if requests == 1 {
			return nil, "", fmt.Errorf("wrapped: %w", generation.HTTPError{StatusCode: http.StatusBadRequest, Body: "unknown stream_options"})
		}
		if _, exists := bodyObject(got.Body)["stream_options"]; exists {
			t.Fatal("retry retained rejected stream_options")
		}
		return nil, "", final
	}}}
	_, _, _, err := runner.ExecuteTextWireStream(context.Background(), generation.Config{}, spec, body, protocol.TextWireChatCompletion, func() *AgentStreamParser {
		parsers++
		return runner.NewAgentParser(protocol.TextWireChatCompletion, nil, nil)
	})
	if requests != 2 || parsers != 2 || err != final {
		t.Fatalf("retry contract changed: requests=%d parsers=%d err=%v", requests, parsers, err)
	}
}

func TestRunnerDoesNotRetryUnrelatedStreamFailure(t *testing.T) {
	upstream := fmt.Errorf("wrapped: %w", generation.HTTPError{StatusCode: http.StatusServiceUnavailable, Body: "stream_options unavailable"})
	requests := 0
	runner := Runner{Host: Host{ExecuteStream: func(context.Context, generation.Config, protocol.RequestSpec, func(string, []byte)) ([]byte, string, error) {
		requests++
		return nil, "", upstream
	}}}
	_, _, _, err := runner.ExecuteTextWireStream(context.Background(), generation.Config{}, protocol.RequestSpec{}, nil, protocol.TextWireChatCompletion, func() *AgentStreamParser {
		return runner.NewAgentParser(protocol.TextWireChatCompletion, nil, nil)
	})
	if requests != 1 || err != upstream || ShouldFallbackTextToChat(err) {
		t.Fatalf("unrelated failure retried or changed: requests=%d err=%v", requests, err)
	}
}

func TestRunnerPayloadFailureKeepsErrorIdentity(t *testing.T) {
	upstream := fmt.Errorf("wrapped: %w", generation.NewPayloadError("tool_choice rejected", "provider rejected"))
	runner := Runner{Host: Host{PostJSON: func(context.Context, generation.Config, string, interface{}, interface{}) error {
		return upstream
	}}}
	_, err := runner.PostAgentRequest(context.Background(), generation.Input{}, "/responses", nil, protocol.TextWireResponses)
	var payload generation.PayloadError
	if err != upstream || !errors.As(err, &payload) || payload.Raw() != "tool_choice rejected" || !IsAgentToolChoiceCompatibilityError(err) {
		t.Fatalf("payload error chain changed: %v", err)
	}
}
