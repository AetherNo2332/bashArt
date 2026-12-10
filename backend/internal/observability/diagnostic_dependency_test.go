package observability

import "testing"

type boundaryDiagnosticStore struct{ DiagnosticStore }
type boundaryDiagnosticBrand struct{ DiagnosticBrandReader }

func TestDiagnosticTypedNilDependenciesFailClosed(t *testing.T) {
	var store *boundaryDiagnosticStore
	var brand *boundaryDiagnosticBrand
	goodStore, goodBrand := &boundaryDiagnosticStore{}, &boundaryDiagnosticBrand{}
	for _, options := range []DiagnosticOptions{
		{Store: store, Brand: goodBrand}, {Store: goodStore, Brand: brand},
		{Store: nil, Brand: goodBrand}, {Store: goodStore, Brand: nil},
	} {
		if _, err := NewDiagnosticService(options); err == nil {
			t.Fatal("missing diagnostic dependency accepted")
		}
	}
	for _, domain := range []*DiagnosticService{
		nil, {store: store, brand: goodBrand}, {store: goodStore, brand: brand},
	} {
		if _, err := domain.PreviewDiagnosticBundle("owner", DiagnosticExportRequest{}); err == nil {
			t.Fatal("invalid preview dependencies accepted")
		}
		if _, err := domain.ExportDiagnosticBundle("owner", DiagnosticExportRequest{}); err == nil {
			t.Fatal("invalid export dependencies accepted")
		}
	}
}
