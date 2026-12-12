package workbench

import (
	"errors"
	"testing"

	"yingce/backend/internal/kernel"
)

type deniedFeatureGate struct {
	feature string
	err     error
}

func (g *deniedFeatureGate) RequireWorkbenchFeature(feature string) error {
	g.feature = feature
	return g.err
}

func TestPublicToolsRequiresFeatureBeforeReadingCatalog(t *testing.T) {
	denied := kernel.Forbidden("工作台未开放")
	for _, tc := range []struct{ kind, feature string }{
		{KindImage, KindImage},
		{KindVideo, KindVideo},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			gate := &deniedFeatureGate{err: denied}
			s := New(nil, nil, nil, gate)
			if _, err := s.PublicTools(tc.kind); !errors.Is(err, denied) {
				t.Fatalf("expected feature rejection, got %v", err)
			}
			if gate.feature != tc.feature {
				t.Fatalf("feature = %q, want %q", gate.feature, tc.feature)
			}
		})
	}
}

func TestPublicToolsRejectsMissingGateAndInvalidKind(t *testing.T) {
	s := New(nil, nil, nil)
	if _, err := s.PublicTools(KindImage); err == nil {
		t.Fatal("missing feature gate must reject public catalog access")
	}
	gate := &deniedFeatureGate{}
	s = New(nil, nil, nil, gate)
	if _, err := s.PublicTools("invalid"); err == nil {
		t.Fatal("invalid kind must reject before accessing feature gate or repository")
	}
	if gate.feature != "" {
		t.Fatalf("invalid kind requested feature %q", gate.feature)
	}
}
