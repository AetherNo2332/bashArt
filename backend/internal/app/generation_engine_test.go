package app

import (
	"context"
	"sync"
	"testing"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
)

func TestGenerationEngineWiresFallbackRegistry(t *testing.T) {
	service := &Service{}
	engine := service.GenerationEngine()
	if engine == nil || engine.ProtocolRegistry() == nil {
		t.Fatalf("engine = %#v", engine)
	}
	if again := service.GenerationEngine(); again != engine {
		t.Fatal("generation engine must be constructed once")
	}
	if (&Service{repo: nil}).GenerationEngine() == nil {
		t.Fatal("engine must be available for test services without repo")
	}
	ctx := context.WithValue(context.Background(), providerAnalyticsKey{}, providerAnalyticsContext{Service: service})
	if generationEngineForContext(ctx) != engine {
		t.Fatal("context execution must share the publicly exposed engine")
	}
}

func TestGenerationEngineConcurrentInitialization(t *testing.T) {
	service := &Service{}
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

func TestGenerationEngineNilReceiverUsesStandalone(t *testing.T) {
	var service *Service
	engine := service.GenerationEngine()
	if engine == nil || engine != standaloneGenerationEngine() {
		t.Fatal("nil receiver must use the standalone engine")
	}
	if generationEngineForContext(context.Background()) != engine {
		t.Fatal("context without a service must use the standalone engine")
	}
	ctx := context.WithValue(context.Background(), providerAnalyticsKey{}, providerAnalyticsContext{})
	if generationEngineForContext(ctx) != engine {
		t.Fatal("context with a nil service must use the standalone engine")
	}
	if engine.ProtocolRegistry() == nil {
		t.Fatal("standalone engine must retain the fallback registry")
	}
}

func TestGenerationEngineReadsLatestRegistrySnapshot(t *testing.T) {
	initial, err := protocol.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	runtime := &pluginRuntime{registry: initial}
	service := &Service{pluginRuntime: runtime}
	engine := service.GenerationEngine()
	if engine.ProtocolRegistry() != initial {
		t.Fatal("engine must read the initial plugin registry")
	}
	replacement, err := protocol.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	runtime.mu.Lock()
	runtime.registry = replacement
	runtime.mu.Unlock()
	if service.GenerationEngine() != engine || engine.ProtocolRegistry() != replacement {
		t.Fatal("existing engine must read the replacement registry")
	}
	runtime.mu.Lock()
	runtime.registry = nil
	runtime.mu.Unlock()
	if engine.ProtocolRegistry() != generation.LoadOfficialFallbackRegistry() {
		t.Fatal("missing plugin registry must use the official fallback registry")
	}
}
