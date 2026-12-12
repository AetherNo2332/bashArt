package observability

import "testing"

type brandSourceStub struct{ name, slug string }

func (s brandSourceStub) DiagnosticBrandIdentity() (string, string) { return s.name, s.slug }

func TestBrandAdapterReadsNarrowSource(t *testing.T) {
	brand, err := (BrandAdapter{Source: brandSourceStub{name: "Canvas", slug: "canvas"}}).DiagnosticBrand()
	if err != nil || brand.Name != "Canvas" || brand.Slug != "canvas" {
		t.Fatalf("brand = %+v, %v", brand, err)
	}
	var source *brandSourceStub
	if _, err := (BrandAdapter{Source: source}).DiagnosticBrand(); err == nil {
		t.Fatal("typed nil brand source accepted")
	}
	if _, err := (BrandAdapter{}).DiagnosticBrand(); err == nil {
		t.Fatal("missing brand source accepted")
	}
}
