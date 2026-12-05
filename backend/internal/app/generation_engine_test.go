package app

import (
	"sync"
	"testing"

	"yingce/backend/internal/generation"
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
	if service.generationEngine() != engine {
		t.Fatal("public and internal execution must share the fully wired engine")
	}
}

func TestGenerationEngineConcurrentInitialization(t *testing.T) {
	service := &Service{}
	engines := make(chan *generation.Engine, 32)
	var workers sync.WaitGroup
	for i := 0; i < cap(engines); i++ {
		workers.Add(1)
		go func(internal bool) {
			defer workers.Done()
			if internal {
				engines <- service.generationEngine()
			} else {
				engines <- service.GenerationEngine()
			}
		}(i%2 == 0)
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
