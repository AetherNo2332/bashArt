package assembly

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	skillsapi "bashart/backend/capability/skills/api"
	skillsagent "bashart/backend/capability/skills/surface/agent"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/toolapi"
	"bashart/backend/foundation/toolcatalog"
	"bashart/backend/foundation/turncontext"
	"bashart/backend/modules/drama"
	dramaapi "bashart/backend/modules/drama/api"
	dramaagent "bashart/backend/modules/drama/surface/agent"
	workbenchapi "bashart/backend/modules/workbench/api"
	workbenchagent "bashart/backend/modules/workbench/surface/agent"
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

// offlineSkillsReader and offlineSkillPrincipals satisfy the skills-owned
// skill.file.read provider constructor for the offline schema export only.
// They open no database or identity service and any actual Invoke fails
// closed.

type offlineSkillsReader struct{}

func (offlineSkillsReader) ReadSkillVersionFiles(context.Context, identity.Principal, string, string) (skillsapi.SaveSkillFilesResult, error) {
	return skillsapi.SaveSkillFilesResult{}, errors.New("assembly: offline skill reader cannot read skill files")
}

type offlineSkillPrincipals struct{}

func (offlineSkillPrincipals) TaskPrincipal(context.Context, string) (identity.Principal, error) {
	return identity.Principal{}, errors.New("assembly: offline skill principal directory cannot resolve a principal")
}

// agentSkillsProviderDeps are the live seams of the skills-owned tool
// provider. They are carried by an explicit option so the offline export can
// substitute fail-closed stubs without opening any service.
type agentSkillsProviderDeps struct {
	skills     skillsagent.Reader
	principals skillsagent.PrincipalDirectory
}

// agentToolProviderOption configures one optional domain tool provider on the
// single registration path newAgentToolProviders.
type agentToolProviderOption func(*agentToolProviderOptions) error

type agentToolProviderOptions struct {
	workbench   toolapi.Provider
	skillsAgent *agentSkillsProviderDeps
}

// withAgentSkillsProvider registers the skills-owned read-only skill.file.read
// provider over the live skills reader and the trusted principal directory.
// Both seams are required; the returned option fails closed when either is
// missing.
func withAgentSkillsProvider(skills skillsagent.Reader, principals skillsagent.PrincipalDirectory) agentToolProviderOption {
	return func(options *agentToolProviderOptions) error {
		if agentSeamNil(skills) {
			return errors.New("assembly: skills agent provider requires a skills reader")
		}
		if agentSeamNil(principals) {
			return errors.New("assembly: skills agent provider requires a principal directory")
		}
		options.skillsAgent = &agentSkillsProviderDeps{skills: skills, principals: principals}
		return nil
	}
}

// agentSeamNil rejects both a nil interface and a typed-nil implementation so
// a missing dependency fails at startup instead of on the first invoke.
func agentSeamNil(value any) bool {
	if value == nil {
		return true
	}
	ref := reflect.ValueOf(value)
	switch ref.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
		return ref.IsNil()
	}
	return false
}

func withWorkbenchTools(w *Workbench) agentToolProviderOption {
	return func(opts *agentToolProviderOptions) error {
		if w == nil || w.Workbench == nil || w.Slice1 == nil || w.Slice1.Identity == nil {
			return errors.New("workbench tools require live services")
		}
		provider, err := workbenchagent.New(workbenchagent.Deps{Workbench: w.Workbench, Resolve: func(ctx context.Context, owner string) (workbenchapi.Principal, error) {
			principal, err := w.Slice1.Identity.TaskPrincipal(ctx, owner)
			return workbenchPrincipalFromIdentity(principal), err
		}})
		opts.workbench = provider
		return err
	}
}

func withWorkbenchSchema(opts *agentToolProviderOptions) error {
	opts.workbench = workbenchagent.SchemaProvider()
	return nil
}

// newAgentToolProviders is the single tool registration path. Both the offline
// schema export (with fail-closed stubs) and the live Platform (with the
// assembled Drama module and the skills provider wired through
// withAgentSkillsProvider) construct the exact same domain-owned providers
// through it. Offline stubs are arguments only to the offline caller; they
// never enter the runtime graph.
func newAgentToolProviders(drama dramaagent.Reader, options ...agentToolProviderOption) ([]toolapi.Provider, error) {
	if drama == nil {
		return nil, fmt.Errorf("assembly: agent tool providers require Drama")
	}
	var opts agentToolProviderOptions
	for _, option := range options {
		if option == nil {
			continue
		}
		if err := option(&opts); err != nil {
			return nil, err
		}
	}
	dramaProvider, err := dramaagent.New(dramaagent.Deps{Reader: drama})
	if err != nil {
		return nil, fmt.Errorf("drama agent tools: %w", err)
	}
	providers := []toolapi.Provider{dramaProvider}
	if opts.skillsAgent != nil {
		skillsProvider, err := skillsagent.New(skillsagent.Deps{
			Skills:     opts.skillsAgent.skills,
			Principals: opts.skillsAgent.principals,
		})
		if err != nil {
			return nil, fmt.Errorf("skills agent tools: %w", err)
		}
		providers = append(providers, skillsProvider)
	}
	if opts.workbench != nil {
		providers = append(providers, opts.workbench)
	}
	return providers, nil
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
	providers, err := newAgentToolProviders(offlineDramaReader{}, withWorkbenchSchema,
		withAgentSkillsProvider(offlineSkillsReader{}, offlineSkillPrincipals{}))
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
