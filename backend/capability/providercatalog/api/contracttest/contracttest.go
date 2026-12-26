// axis: none
// Package contracttest provides zero-IO fake ports and the constructor
// contract for capability/providercatalog. Because ports declared in
// api/deps.go may only be named by assembly/, module.go and api/**, consumer
// tests use NewDeps() so they never spell api.Deps directly (guard G3).
package contracttest

import (
	"context"
	"testing"
	"time"

	"bashart/backend/capability/providercatalog/api"
)

// SampleCatalog is a minimal valid remote catalog document for contract tests.
// Its promotion periods are relative to SampleNow.
const SampleCatalog = `{
  "schemaVersion": 1,
  "updatedAt": "2026-12-24T00:00:00Z",
  "tags": [
    {"id": "hot", "label": "热门", "tone": "amber"},
    {"id": "value", "label": "高性价比", "tone": "green"}
  ],
  "providers": [
    {
      "id": "alpha",
      "name": "Alpha Cloud",
      "tags": ["hot"],
      "logo": "/logos/alpha.png",
      "summary": "推荐服务商",
      "website": "https://alpha.example.com",
      "startsAt": "2026-01-01T00:00:00Z",
      "endsAt": "2027-01-01T00:00:00Z",
      "permanent": false,
      "connection": {"baseUrl": "https://api.alpha.example.com/v1"},
      "keyGuide": {
        "url": "https://alpha.example.com/keys",
        "steps": ["登录控制台", "创建 API Key"],
        "keyPattern": "^sk-[A-Za-z0-9]+$",
        "promo": "新用户赠送额度"
      },
      "models": [
        {
          "modelKey": "alpha/chat",
          "providerModelKey": "alpha-chat-v1",
          "displayName": "Alpha Chat",
          "capability": "text",
          "protocol": "openai-chat",
          "description": "通用对话模型",
          "icon": "chat",
          "priceTiers": [
            {"selector": null, "billingMode": "token", "inputPerMillion": 2, "outputPerMillion": 6, "cachedPerMillion": 0.5, "cacheWritePerMillion": 0.25}
          ]
        },
        {
          "modelKey": "alpha/image",
          "providerModelKey": "alpha-image-v1",
          "displayName": "Alpha Image",
          "capability": "image",
          "protocol": "volcengine-jimeng",
          "description": "图像模型",
          "icon": "image",
          "priceTiers": [
            {"selector": {"resolution": "1024x1024"}, "billingMode": "fixed_request", "cost": 0.2}
          ]
        }
      ]
    },
    {
      "id": "expired",
      "name": "Expired Provider",
      "startsAt": "2025-01-01T00:00:00Z",
      "endsAt": "2026-01-01T00:00:00Z",
      "permanent": false,
      "connection": {"baseUrl": "https://api.expired.example.com/v1"},
      "models": [
        {
          "modelKey": "expired/chat",
          "capability": "text",
          "protocol": "openai-chat",
          "priceTiers": [{"billingMode": "fixed_request", "cost": 1}]
        }
      ]
    }
  ]
}`

// SampleNow is the fixed clock used with SampleCatalog.
func SampleNow() time.Time {
	return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
}

// Catalog is the fake outbound catalog fetcher.
type Catalog struct {
	Response api.CatalogResponse
	Err      error
	Calls    []api.CatalogRequest
}

func (c *Catalog) Fetch(_ context.Context, req api.CatalogRequest) (api.CatalogResponse, error) {
	c.Calls = append(c.Calls, req)
	if c.Err != nil {
		return api.CatalogResponse{}, c.Err
	}
	return c.Response, nil
}

// Upstream is the fake administrator API key validator.
type Upstream struct {
	Models []string
	Err    error
	Calls  []string
}

func (u *Upstream) ValidateKey(_ context.Context, baseURL, apiKey string) ([]string, error) {
	u.Calls = append(u.Calls, baseURL+"|"+apiKey)
	if u.Err != nil {
		return nil, u.Err
	}
	return append([]string(nil), u.Models...), nil
}

// Installer is the fake channeladmin write port.
type Installer struct {
	Result api.ChannelInstallResult
	Err    error
	Last   api.ChannelInstallRequest
	Calls  int
}

func (i *Installer) Install(_ context.Context, req api.ChannelInstallRequest) (api.ChannelInstallResult, error) {
	i.Last = req
	i.Calls++
	if i.Err != nil {
		return api.ChannelInstallResult{}, i.Err
	}
	return i.Result, nil
}

// Protocols is the fake protocol support decider.
type Protocols struct {
	OK      bool
	Allowed map[string]bool
}

func (p *Protocols) Supported(protocol, _ string) bool {
	if p.Allowed != nil {
		return p.Allowed[protocol]
	}
	return p.OK
}

// Installed is the fake installed-count reader.
type Installed struct {
	Values map[string]int
	Err    error
}

func (i *Installed) Counts(_ context.Context, _ []string) (map[string]int, error) {
	if i.Err != nil {
		return nil, i.Err
	}
	out := make(map[string]int, len(i.Values))
	for k, v := range i.Values {
		out[k] = v
	}
	return out, nil
}

// Bundle holds every fake port wired into a dependency statement.
type Bundle struct {
	Catalog   *Catalog
	Upstream  *Upstream
	Installer *Installer
	Protocols *Protocols
	Installed *Installed
}

// NewDeps returns a valid dependency statement with a live sample catalog and
// all ports wired. Callers mutate individual fields to exercise failure paths.
func NewDeps() (api.Deps, *Bundle) {
	bundle := &Bundle{
		Catalog: &Catalog{Response: api.CatalogResponse{
			Status: 200,
			ETag:   "v1",
			Body:   []byte(SampleCatalog),
		}},
		Upstream: &Upstream{Models: []string{"alpha-chat-v1", "models/alpha-image-v1", "extra-model"}},
		Installer: &Installer{Result: api.ChannelInstallResult{
			ChannelID:           "CHANNEL-1",
			ChannelName:         "Alpha Cloud",
			InstalledModelCount: 1,
		}},
		Protocols: &Protocols{Allowed: map[string]bool{"openai-chat": true}},
		Installed: &Installed{Values: map[string]int{"alpha": 2}},
	}
	return api.Deps{
		CatalogURL: "https://catalog.example.com/v1/catalog.json",
		Catalog:    bundle.Catalog,
		Upstream:   bundle.Upstream,
		Installer:  bundle.Installer,
		Protocols:  bundle.Protocols,
		Installed:  bundle.Installed,
		Now:        SampleNow,
	}, bundle
}

// Run checks the constructor contract without naming api.Deps in a consumer
// test file. Invalid catalog URLs must fail closed at construction.
func Run[T any](t *testing.T, newModule func(api.Deps) (T, error)) {
	t.Helper()
	cases := []struct {
		name string
		url  string
	}{
		{"empty catalog url", ""},
		{"relative catalog url", "catalog.json"},
		{"http catalog url", "http://catalog.example.com/v1/catalog.json"},
		{"userinfo in catalog url", "https://user:pass@catalog.example.com/v1/catalog.json"},
	}
	for _, tc := range cases {
		deps, _ := NewDeps()
		deps.CatalogURL = tc.url
		_, err := newModule(deps)
		if err == nil {
			t.Errorf("%s: New accepted invalid catalog URL", tc.name)
		}
	}
	deps, _ := NewDeps()
	_, err := newModule(deps)
	if err != nil {
		t.Errorf("valid deps: New returned error %v", err)
	}
}
