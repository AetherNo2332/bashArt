package app

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func TestGenerationEngineWiresFallbackRegistry(t *testing.T) {
	service := step16GenerationServiceForTest()
	engine := service.GenerationEngine()
	if engine == nil || engine.ProtocolRegistry() == nil {
		t.Fatalf("engine = %#v", engine)
	}
	if again := service.GenerationEngine(); again != engine {
		t.Fatal("generation engine must be constructed once")
	}
	if (&Service{repo: nil}).GenerationEngine() != nil {
		t.Fatal("missing injection must fail closed")
	}
	ctx := generation.WithExecution(context.Background(), generation.ExecutionMetadata{}, generation.Effects{Engine: engine})
	if generationEngineForContext(ctx) != engine {
		t.Fatal("context execution must share the publicly exposed engine")
	}
}

func TestGenerationEngineConcurrentInitialization(t *testing.T) {
	service := step16GenerationServiceForTest()
	engines := make(chan *generation.Engine, 32)
	var workers sync.WaitGroup
	for i := 0; i < cap(engines); i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			engines <- service.GenerationEngine()
		}()
	}
	workers.Wait()
	close(engines)
	want := service.GenerationEngine()
	for engine := range engines {
		if engine != want {
			t.Fatal("concurrent callers received different generation engines")
		}
	}
}

func TestGenerationEngineNilReceiverFailsClosed(t *testing.T) {
	var service *Service
	if service.GenerationEngine() != nil {
		t.Fatal("nil Service must not construct another Engine")
	}
	if (&Service{}).GenerationEngine() != nil {
		t.Fatal("unconfigured Service must fail closed")
	}
}

func TestGenerationEngineReadsLatestRegistrySnapshot(t *testing.T) {
	initial, err := protocol.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	current := initial
	service := &Service{GenerationExecution: step16InjectedExecution{generation.NewEngine(generation.Deps{RegistryFn: func() *protocol.Registry { return current }})}}
	engine := service.GenerationEngine()
	if engine.ProtocolRegistry() != initial {
		t.Fatal("engine must read the initial plugin registry")
	}
	replacement, err := protocol.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	current = replacement
	if service.GenerationEngine() != engine || engine.ProtocolRegistry() != replacement {
		t.Fatal("existing engine must read the replacement registry")
	}
	current = nil
	if engine.ProtocolRegistry() != generation.LoadOfficialFallbackRegistry() {
		t.Fatal("missing plugin registry must use the official fallback registry")
	}
}

type step16InjectedExecution struct{ engine *generation.Engine }

func (p step16InjectedExecution) Engine() *generation.Engine { return p.engine }
func (p step16InjectedExecution) ResolveConfig(c generation.Config) (generation.Config, error) {
	return c, generation.ErrExecutionUnavailable
}
func (p step16InjectedExecution) WithTask(ctx context.Context, t model.Task) context.Context {
	return generation.WithExecution(ctx, generation.ExecutionMetadata{Task: &t, TaskID: t.ID}, generation.Effects{Engine: p.engine})
}
func (p step16InjectedExecution) RunMode(context.Context, generation.Input) (json.RawMessage, error) {
	return nil, generation.ErrExecutionUnavailable
}
func (p step16InjectedExecution) Hydrate(string, *generation.Input, generation.MediaHydrationPolicy) error {
	return generation.ErrExecutionUnavailable
}
func step16GenerationServiceForTest() *Service {
	return &Service{GenerationExecution: step16InjectedExecution{generation.NewEngine(generation.Deps{})}}
}
