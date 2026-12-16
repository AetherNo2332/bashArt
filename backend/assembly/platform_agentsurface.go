package assembly

import (
	"fmt"

	"bashart/backend/capability/agent/route"
	agentcontextapi "bashart/backend/capability/agentcontext/api"
	"bashart/backend/foundation/toolapi"
	critiqueagent "bashart/backend/modules/critique/surface/agent"
	dramaagent "bashart/backend/modules/drama/surface/agent"
)

// wirePlatformAgentProviders builds the explicit domain provider lists on the
// same M1 graph. The S4 runtime consumes these lists (instead of constructing
// a second catalog) when it registers the immutable tool catalog and context
// runner. Constructing them here also fails startup on duplicate/invalid tool
// specs before any worker can run.
func wirePlatformAgentProviders(p *Platform) error {
	if p == nil || p.Critique == nil || p.Drama == nil {
		return fmt.Errorf("assembly: platform Critique and Drama are required for Agent providers")
	}
	critiqueTools, err := critiqueagent.New(p.Critique)
	if err != nil {
		return fmt.Errorf("assembly: critique agent tools: %w", err)
	}
	critiqueContext, err := critiqueagent.NewContextProvider(p.Critique)
	if err != nil {
		return fmt.Errorf("assembly: critique agent context: %w", err)
	}
	dramaTools, err := dramaagent.New(dramaagent.Deps{Reader: p.Drama})
	if err != nil {
		return fmt.Errorf("assembly: drama agent tools: %w", err)
	}
	dramaContext, err := dramaagent.NewContextProvider(p.Drama)
	if err != nil {
		return fmt.Errorf("assembly: drama agent context: %w", err)
	}
	providers := []toolapi.Provider{critiqueTools, dramaTools}
	catalog, err := route.New(route.Deps{Providers: providers})
	if err != nil {
		return fmt.Errorf("assembly: agent tool catalog: %w", err)
	}
	p.toolProviders = providers
	p.contextProviders = []agentcontextapi.Provider{critiqueContext, dramaContext}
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
