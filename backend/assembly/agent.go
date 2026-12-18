package assembly

import (
	"context"
	"fmt"

	"bashart/backend/foundation/toolapi"
	"bashart/backend/foundation/toolcatalog"
	"bashart/backend/foundation/turncontext"
	"bashart/backend/modules/drama"
	dramaapi "bashart/backend/modules/drama/api"
	dramaagent "bashart/backend/modules/drama/surface/agent"
)

// offlineDramaReader satisfies the provider constructor for the offline schema
// export only: the exported tool specs come from the same provider code, but no
// DB or service is opened at export time. Any actual Invoke on this stub fails
// closed.

type offlineDramaReader struct{}

func (offlineDramaReader) ListWorks(context.Context, dramaapi.Caller) ([]dramaapi.Work, error) {
	return nil, nil
}
func (offlineDramaReader) ListEpisodes(context.Context, dramaapi.Caller, string) ([]dramaapi.Episode, error) {
	return nil, nil
}
func (offlineDramaReader) EpisodeContext(context.Context, dramaapi.Caller, string, string) (dramaapi.EpisodeContext, error) {
	return dramaapi.EpisodeContext{}, nil
}

// newAgentToolProviders is the single tool registration path. Both the offline
// schema export (with fail-closed stubs) and the live Platform (with the
// assembled Drama module) construct the exact same domain-owned providers
// through it. Offline stubs are arguments only to the offline caller; they
// never enter the runtime graph.
func newAgentToolProviders(drama dramaagent.Reader) ([]toolapi.Provider, error) {
	if drama == nil {
		return nil, fmt.Errorf("assembly: agent tool providers require Drama")
	}
	dramaProvider, err := dramaagent.New(dramaagent.Deps{Reader: drama})
	if err != nil {
		return nil, fmt.Errorf("drama agent tools: %w", err)
	}
	return []toolapi.Provider{dramaProvider}, nil
}

// newAgentContextProviders is the single context provider registration path
// over the domain seam. Context providers read the frozen turn and authorize
// every fetch through their own domain ports; they never write.
func newAgentContextProviders(drama dramaagent.Reader) ([]turncontext.Provider, error) {
	if drama == nil {
		return nil, fmt.Errorf("assembly: agent context providers require Drama")
	}
	dramaContext, err := dramaagent.NewContextProvider(drama)
	if err != nil {
		return nil, fmt.Errorf("drama agent context: %w", err)
	}
	return []turncontext.Provider{dramaContext}, nil
}

// AgentToolProviders is the offline schema export entry. It renders the tool
// specs from the same provider constructors the runtime uses, with fail-closed
// stubs as the domain seams so no database, task or identity service is opened
// at export time. Any actual Invoke on these stubs fails closed. The runtime
// never calls this function: it builds its providers from live modules in
// wirePlatformAgentProviders.
func AgentToolProviders() []toolapi.Provider {
	providers, err := newAgentToolProviders(offlineDramaReader{})
	if err != nil {
		return nil
	}
	return providers
}

// ExportAgentToolSchema renders the offline tool-schema document from the
// same explicit AgentToolProviders registration. The command in cmd/ imports
// only assembly (never a capability implementation package).
func ExportAgentToolSchema() ([]byte, int, error) {
	catalog, err := toolcatalog.New(toolcatalog.Deps{Providers: AgentToolProviders()})
	if err != nil {
		return nil, 0, err
	}
	body, err := toolcatalog.ExportSchema(catalog.Catalog())
	if err != nil {
		return nil, 0, err
	}
	return body, len(catalog.Catalog()), nil
}

// The live domain module is the production implementation of the seam the
// shared registration path consumes. This fails compilation if a module drops a
// provider-required method instead of discovering it at startup.
var _ dramaagent.Reader = (*drama.Module)(nil)
