package ecommerceknowledge

import (
	"encoding/json"
	"errors"
	"testing"
	"yingce/backend/internal/model"
)

type bootstrapProbe struct {
	BootstrapStoreTxPort
	counts json.RawMessage
	cause  error
}

func (p *bootstrapProbe) EcommerceKnowledgeSource(string) (*model.EcommerceKnowledgeSource, error) {
	return &model.EcommerceKnowledgeSource{}, nil
}
func (p *bootstrapProbe) UpdateBuiltinEcommerceKnowledgeSource(*model.EcommerceKnowledgeSource) error {
	return nil
}
func (p *bootstrapProbe) BuiltinKnowledgeDomainStatusCounts(string) (json.RawMessage, error) {
	return p.counts, p.cause
}

func TestBootstrapRejectsMissingTransactionStore(t *testing.T) {
	var typedNil *bootstrapProbe
	for _, store := range []BootstrapStoreTxPort{nil, typedNil} {
		report, err := EnsureBuiltin(nil, func(fn func(BootstrapStoreTxPort) error) error { return fn(store) })
		if err == nil || report != nil {
			t.Fatalf("accepted missing store %T: %v,%v", store, report, err)
		}
	}
}
func TestBootstrapPreservesTransactionAndDecodeErrors(t *testing.T) {
	cause := errors.New("transaction failed")
	report, err := EnsureBuiltin(nil, func(func(BootstrapStoreTxPort) error) error { return cause })
	if report != nil || !errors.Is(err, cause) {
		t.Fatalf("transaction error lost: %v,%v", report, err)
	}
	for _, probe := range []*bootstrapProbe{{counts: json.RawMessage(`{"KB01":`)}, {cause: cause}} {
		report, err = EnsureBuiltin(nil, func(fn func(BootstrapStoreTxPort) error) error { return fn(probe) })
		if report != nil || err == nil {
			t.Fatalf("invalid statistics accepted: %v,%v", report, err)
		}
		if probe.cause != nil && !errors.Is(err, cause) {
			t.Fatalf("store error lost: %v", err)
		}
	}
}
