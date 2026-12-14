package logicalmodel

import (
	"testing"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/capability/logicalmodel/api/contracttest"
)

func bundle(m *Module) contracttest.Bundle {
	return contracttest.Bundle{Directory: m, Admin: m, Router: m, Groups: m, Attempts: m}
}

func TestLogicalModelContractThroughModule(t *testing.T) {
	contracttest.Run(t, New, bundle)
}

func TestNewRejectsMissingPorts(t *testing.T) {
	deps := contracttest.NewMemory().Deps()
	deps.Store = nil
	if _, err := New(deps); err == nil {
		t.Fatal("nil store accepted")
	}
	deps = contracttest.NewMemory().Deps()
	deps.Audit = nil
	if _, err := New(deps); err == nil {
		t.Fatal("nil audit accepted")
	}
}

var _ api.Groups = (*Module)(nil)
