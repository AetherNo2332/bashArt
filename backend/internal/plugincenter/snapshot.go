package plugincenter

import "yingce/backend/internal/protocol"

// NewSnapshot constructs an in-memory runtime from frozen registry facts.
func NewSnapshot(records []Record, registry *protocol.Registry) *Runtime {
	runtime := &Runtime{plugins: make(map[string]Record, len(records)), registry: registry}
	for _, record := range records {
		runtime.plugins[record.Metadata.ID] = record
	}
	return runtime
}

// SetRegistry replaces the current registry atomically for runtime refreshes.
func (c *Runtime) SetRegistry(registry *protocol.Registry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.registry = registry
}

// WriteRegistry stores records with the same atomic publication as runtime mutations.
func WriteRegistry(path string, records []RegistryRecord) error {
	return (&Runtime{registryPath: path}).WriteRegistry(records)
}
