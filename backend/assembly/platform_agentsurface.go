package assembly

import (
	"fmt"

	"bashart/backend/capability/agent/route"
	agentcontextapi "bashart/backend/capability/agentcontext/api"
	"bashart/backend/foundation/toolapi"
)

// wirePlatformAgentProviders builds the explicit domain provider lists on the
// same M1 graph through the shared registration path in agent.go (the same
// constructors the offline schema export uses). The S4 runtime consumes these
// lists (instead of constructing a second catalog) when it registers the
// immutable tool catalog and context runner. Constructing them here also fails
// startup on duplicate/invalid tool specs before any worker can run. Only the
// live Critique and Drama modules are passed; the offline export stubs never
// enter this graph.
func wirePlatformAgentProviders(p *Platform) error {
	if p == nil || p.Critique == nil || p.Drama == nil {
		return fmt.Errorf("assembly: platform Critique and Drama are required for Agent providers")
	}
	providers, err := newAgentToolProviders(p.Critique, p.Drama)
	if err != nil {
		return fmt.Errorf("assembly: %w", err)
	}
	contextProviders, err := newAgentContextProviders(p.Critique, p.Drama)
	if err != nil {
		return fmt.Errorf("assembly: %w", err)
	}
	catalog, err := route.New(route.Deps{Providers: providers})
	if err != nil {
		return fmt.Errorf("assembly: agent tool catalog: %w", err)
	}
	p.toolProviders = providers
	p.contextProviders = contextProviders
	p.toolCatalog = catalog
	return nil
}

// AgentToolProviders returns the immutable provider list assembled on this
// platform. It is separate from the S4-owned package-level registry function;
// S4's runtime can attach these once its route runner is built.
func (p *Platform) AgentToolProviders() []toolapi.Provider {
	if p == nil {
		return nil
	}
	return append([]toolapi.Provider(nil), p.toolProviders...)
}

// AgentContextProviders returns Critique's report context provider and Drama's
// episode context provider for the Agent context runner.
func (p *Platform) AgentContextProviders() []agentcontextapi.Provider {
	if p == nil {
		return nil
	}
	return append([]agentcontextapi.Provider(nil), p.contextProviders...)
}

// AgentToolCatalog is the frozen catalog built from the provider list above.
func (p *Platform) AgentToolCatalog() *route.T {
	if p == nil {
		return nil
	}
	return p.toolCatalog
}
