package channeladmin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
)

// ModelTestFunc adapts one provider probe callback to ModelTestPort. The
// callback stays lazy so composition can bind it before its owner is ready.
type ModelTestFunc func(context.Context, ModelTestRequest) error

var _ ModelTestPort = ModelTestFunc(nil)

func (f ModelTestFunc) RunAdminModelTest(ctx context.Context, req ModelTestRequest) error {
	if f == nil {
		return ErrRuntimeUnavailable
	}
	return f(ctx, req)
}

// CatalogHTTPFunc adapts one catalog fetch callback to CatalogHTTPPort.
type CatalogHTTPFunc func(context.Context, CatalogHTTPRequest) ([]byte, error)

var _ CatalogHTTPPort = CatalogHTTPFunc(nil)

func (f CatalogHTTPFunc) FetchChannelCatalog(ctx context.Context, req CatalogHTTPRequest) ([]byte, error) {
	if f == nil {
		return nil, ErrRuntimeUnavailable
	}
	return f(ctx, req)
}

// CatalogFetcher resolves the generation engine when a catalog fetch runs, not
// when the channel runtime is assembled.
type CatalogFetcher func() *generation.Engine

var _ CatalogHTTPPort = CatalogFetcher(nil)

func (f CatalogFetcher) FetchChannelCatalog(ctx context.Context, req CatalogHTTPRequest) ([]byte, error) {
	if f == nil {
		return nil, ErrRuntimeUnavailable
	}
	return FetchChannelCatalog(f(), ctx, req)
}

// FetchChannelCatalog serves the provider catalog endpoint through the
// generation engine's outbound policy.
func FetchChannelCatalog(engine *generation.Engine, ctx context.Context, req CatalogHTTPRequest) ([]byte, error) {
	if engine == nil {
		return nil, ErrRuntimeUnavailable
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(u.Path, "/models") {
		return nil, errors.New("仅允许获取模型目录")
	}
	return engine.ExecuteProtocolRequest(ctx, generation.Config{BaseURL: u.Scheme + "://" + u.Host, Headers: req.Headers}, protocol.RequestSpec{Method: http.MethodGet, Path: u.RequestURI(), OriginPath: true})
}
