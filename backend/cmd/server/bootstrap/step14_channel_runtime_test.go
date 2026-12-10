package bootstrap

import (
	"context"
	"errors"
	"testing"
	"yingce/backend/internal/channeladmin"
)

func TestStep14ChannelCatalogResolvesFetchPortAtCallTime(t *testing.T) {
	calls := 0
	host := step14ChannelHost{ports: step14ChannelPorts{
		FetchCatalog: func(context.Context, channeladmin.CatalogHTTPRequest) ([]byte, error) {
			calls++
			return []byte(`{"data":[]}`), nil
		},
	}}
	if calls != 0 {
		t.Fatalf("catalog fetch resolved during assembly: calls=%d", calls)
	}
	body, err := host.FetchChannelCatalog(context.Background(), channeladmin.CatalogHTTPRequest{URL: "https://example.invalid/v1/models"})
	if err != nil || string(body) != `{"data":[]}` || calls != 1 {
		t.Fatalf("catalog fetch=%q err=%v calls=%d", body, err, calls)
	}
}

func TestStep14ChannelCatalogRejectsMissingPorts(t *testing.T) {
	if _, err := (step14ChannelHost{}).FetchChannelCatalog(context.Background(), channeladmin.CatalogHTTPRequest{}); !errors.Is(err, channeladmin.ErrRuntimeUnavailable) {
		t.Fatalf("missing fetch port=%v", err)
	}
	if _, err := step14FetchChannelCatalog(nil, context.Background(), channeladmin.CatalogHTTPRequest{URL: "https://example.invalid/v1/models"}); !errors.Is(err, channeladmin.ErrRuntimeUnavailable) {
		t.Fatalf("missing engine=%v", err)
	}
}
