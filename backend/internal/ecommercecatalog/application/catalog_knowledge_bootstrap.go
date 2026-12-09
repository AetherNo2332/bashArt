package application

import (
	"log/slog"

	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/ecommerceknowledge"
	"yingce/backend/internal/ecommerceskills"
	"yingce/backend/internal/model"
)

// Built-in KB01-KB10 knowledge is shipped with the binary and copied into the
// database so administrators can disable a domain source or reject one entry.
// Each entry keeps a stable ID; DedupHash is the hash of the content as last
// written by the bootstrap, which lets an upgrade detect local edits.
const ecommerceBuiltinKnowledgePrefix = ecommerceknowledge.BuiltinSourcePrefix

type ecommerceBuiltinSourceSpec = ecommerceknowledge.BuiltinSourceSpec

var ecommerceBuiltinSourceSpecs = ecommerceknowledge.BuiltinSourceSpecs

func ecommerceBuiltinSourceID(domain string) string {
	return ecommerceknowledge.BuiltinSourceID(domain)
}

// ecommerceBuiltinKnowledgeEntries returns normalized KB01-KB10 entries.
// Timestamps are left zero; the bootstrap assigns them at write time.
func ecommerceBuiltinKnowledgeEntries() []model.EcommerceKnowledgeEntry {
	return ecommerceknowledge.NormalizeEntries(
		ecommerceknowledge.BuiltinDomainEntries(),
		ecommerceagent.ProductDesignKnowledge(),
		ecommerceskills.ManagedKnowledgeEntries(),
		industryBranchKnowledge(),
	)
}

func ecommerceKnowledgeContentHash(entry model.EcommerceKnowledgeEntry) string {
	return ecommerceknowledge.ContentHash(entry)
}

func ecommerceKnowledgeVersionNewer(shipped, stored string) bool {
	return ecommerceknowledge.VersionNewer(shipped, stored)
}

type EcommerceKnowledgeBootstrapReport = ecommerceknowledge.BootstrapReport

func (s *Runtime) EnsureBuiltinEcommerceKnowledge() (*EcommerceKnowledgeBootstrapReport, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	return s.EnsureBuiltinEcommerceKnowledgeEntries(ecommerceBuiltinKnowledgeEntries())
}
func (s *Runtime) EnsureBuiltinEcommerceKnowledgeEntries(entries []model.EcommerceKnowledgeEntry) (*EcommerceKnowledgeBootstrapReport, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	return ecommerceknowledge.EnsureBuiltin(entries, s.bootstrapTx)
}

// ecommerceBuiltinKnowledgeFallback supplies shipped entries only for domains
// whose source row has never been bootstrapped. Once a source exists the
// database is authoritative, so disabling or rejecting knowledge takes effect.
func ecommerceBuiltinKnowledgeFallback(sources []model.EcommerceKnowledgeSource) []model.EcommerceKnowledgeEntry {
	present := map[string]bool{}
	for _, source := range sources {
		present[source.ID] = true
	}
	fallback := []model.EcommerceKnowledgeEntry{}
	for _, entry := range ecommerceBuiltinKnowledgeEntries() {
		if !present[entry.SourceID] {
			fallback = append(fallback, entry)
		}
	}
	if len(fallback) > 0 {
		slog.Debug("ecommerce builtin knowledge fallback in use", "entries", len(fallback))
	}
	return fallback
}

func BuiltinKnowledgeEntries() []model.EcommerceKnowledgeEntry {
	return ecommerceBuiltinKnowledgeEntries()
}
func BuiltinKnowledgeFallback(sources []model.EcommerceKnowledgeSource) []model.EcommerceKnowledgeEntry {
	return ecommerceBuiltinKnowledgeFallback(sources)
}
