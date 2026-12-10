package protocol

// ProtocolRegistryPort supplies the current runtime snapshot. Consumers must
// acquire it for each operation and treat it as immutable. The owner publishes
// replacements after plugin installation, enablement or removal.
type ProtocolRegistryPort interface {
	ProtocolRegistry() *Registry
}
