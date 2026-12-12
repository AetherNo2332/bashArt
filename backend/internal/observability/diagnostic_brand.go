package observability

import "errors"

// BrandSource is the deployment owner of the diagnostic brand identity. It
// stays a narrow reader so diagnostics never retains the whole host.
type BrandSource interface {
	DiagnosticBrandIdentity() (string, string)
}

// BrandAdapter adapts an explicit brand source to the diagnostic service.
type BrandAdapter struct{ Source BrandSource }

func (a BrandAdapter) DiagnosticBrand() (DiagnosticBrand, error) {
	if nilDiagnosticDependency(a.Source) {
		return DiagnosticBrand{}, errors.New("diagnostics: brand source is unavailable")
	}
	name, slug := a.Source.DiagnosticBrandIdentity()
	return DiagnosticBrand{Name: name, Slug: slug}, nil
}
