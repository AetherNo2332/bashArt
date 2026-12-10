package bootstrap

import (
	"context"
	"errors"
	"testing"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider/text"
)

func TestStep16GenerationUnconfiguredFailsClosed(t *testing.T) {
	for _, runtime := range []*step16GenerationRuntime{nil, {}} {
		if _, err := runtime.RunMode(context.Background(), generation.Input{Mode: "text"}); !errors.Is(err, generation.ErrExecutionUnavailable) {
			t.Fatalf("RunMode error=%v", err)
		}
		if _, _, err := runtime.readStagedImage(context.Background(), generation.Config{}, "https://provider.example/image", 1024); !errors.Is(err, generation.ErrExecutionUnavailable) {
			t.Fatalf("ReadImage error=%v", err)
		}
		if _, handled, err := runtime.recoverProtocolMedia(context.Background(), generation.Config{}, "image", nil); !handled || !errors.Is(err, generation.ErrExecutionUnavailable) {
			t.Fatalf("recovery handled=%v error=%v", handled, err)
		}
		ctx := runtime.WithTask(context.Background(), model.Task{ID: "task"})
		if _, err := providerTransportForContext(ctx); !errors.Is(err, generation.ErrExecutionUnavailable) {
			t.Fatalf("transport error=%v", err)
		}
	}
}

func TestStep16TextLateBindingDoesNotIssueRequests(t *testing.T) {
	for _, get := range []func() *step16GenerationRuntime{nil, func() *step16GenerationRuntime { return nil }} {
		runner := newStep16GenerationTextRunner(get, text.Host{}, nil)
		config := generation.Config{BaseURL: "https://provider.example"}
		if err := runner.Host.PostJSON(context.Background(), config, "/submit", nil, nil); !errors.Is(err, generation.ErrExecutionUnavailable) {
			t.Fatalf("PostJSON error=%v", err)
		}
		if _, _, err := runner.Host.PostStream(context.Background(), config, "/submit", nil, nil); !errors.Is(err, generation.ErrExecutionUnavailable) {
			t.Fatalf("PostStream error=%v", err)
		}
	}
}

func TestStep16ProviderTransportKeepsArkSuppression(t *testing.T) {
	ctx := generation.WithExecution(context.Background(), generation.ExecutionMetadata{TaskID: "task"}, generation.Effects{})
	if _, err := providerTransportForContext(ctx); !errors.Is(err, generation.ErrExecutionUnavailable) {
		t.Fatalf("unconfigured execution error=%v", err)
	}
	client, err := providerTransportForContext(generation.WithoutExecutionEffects(ctx))
	if err != nil || client != step16StandaloneTransport {
		t.Fatalf("suppressed transport=%T error=%v", client, err)
	}
}
