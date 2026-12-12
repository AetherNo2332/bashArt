package ecommerceknowledge

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

type bootstrapProbe struct {
	BootstrapStoreTxPort
	counts json.RawMessage
	cause  error
}

type builtinSourceProbe struct {
	BootstrapStoreTxPort
	existing bool
	writes   []model.EcommerceKnowledgeSource
}

func (p *builtinSourceProbe) EcommerceKnowledgeSource(string) (*model.EcommerceKnowledgeSource, error) {
	if p.existing {
		return &model.EcommerceKnowledgeSource{Name: "stale"}, nil
	}
	return &model.EcommerceKnowledgeSource{}, gorm.ErrRecordNotFound
}
func (p *builtinSourceProbe) CreateEcommerceKnowledgeSource(source *model.EcommerceKnowledgeSource) error {
	p.writes = append(p.writes, *source)
	return nil
}
func (p *builtinSourceProbe) UpdateBuiltinEcommerceKnowledgeSource(source *model.EcommerceKnowledgeSource) error {
	p.writes = append(p.writes, *source)
	return nil
}
func TestBuiltinSourcesPersistDeclaredIdentityAndMetadata(t *testing.T) {
	for _, existing := range []bool{false, true} {
		probe := &builtinSourceProbe{existing: existing}
		report := &BootstrapReport{}
		if err := ensureBuiltinSources(probe, nil, time.Now(), report); err != nil {
			t.Fatal(err)
		}
		if len(probe.writes) != len(BuiltinSourceSpecs) {
			t.Fatalf("sources = %d", len(probe.writes))
		}
		for index, spec := range BuiltinSourceSpecs {
			row := probe.writes[index]
			if row.ID != BuiltinSourceID(spec.Domain) || row.Name != spec.Name || row.URL != spec.URL {
				t.Fatalf("existing=%v persisted lookup result instead of declared source: %#v", existing, row)
			}
		}
	}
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
