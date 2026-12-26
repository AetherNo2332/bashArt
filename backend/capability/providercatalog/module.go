package providercatalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"bashart/backend/capability/providercatalog/api"
	"bashart/backend/capability/providercatalog/source"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/outbound"
)

const (
	notModifiedStatus   = http.StatusNotModified
	okStatus            = http.StatusOK
	maxChannelNameRunes = 80
)

// Module is the provider catalog aggregate. The injected ports are immutable
// after New; the in-memory catalog snapshot is guarded by mu. There is no
// background polling: fetching happens only on explicit View/Refresh/Verify/
// Install requests.
type Module struct {
	mu         sync.Mutex
	catalogURL string
	disabled   bool
	fetch      api.CatalogFetcher
	upstream   api.UpstreamValidator
	installer  api.ChannelInstaller
	protocols  api.ProtocolSupport
	installed  api.InstalledCounter
	parser     *source.T
	now        func() time.Time

	snapshot  *api.CatalogSnapshot
	etag      string
	fetchedAt time.Time
	lastError string
}

// New validates the injected catalog URL and builds the capability. Nil ports
// are accepted and fail closed with ErrUnavailable at call time. An explicitly
// disabled catalog needs no URL and returns SourceDisabled without egress; an
// enabled catalog requires a valid https URL without credentials.
func New(deps api.Deps) (*Module, error) {
	rawURL := strings.TrimSpace(deps.CatalogURL)
	catalogURL := ""
	if rawURL == "" {
		if !deps.Disabled {
			return nil, errors.New("providercatalog: CatalogURL is required")
		}
	} else {
		u, err := outbound.CheckURL(rawURL, outbound.Policy{})
		if err != nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil || u.Hostname() == "" {
			return nil, errors.New("providercatalog: CatalogURL must be an https URL without credentials")
		}
		catalogURL = u.String()
	}
	parser, err := source.New(source.Deps{})
	if err != nil {
		return nil, err
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &Module{
		catalogURL: catalogURL,
		disabled:   deps.Disabled,
		fetch:      deps.Catalog,
		upstream:   deps.Upstream,
		installer:  deps.Installer,
		protocols:  deps.Protocols,
		installed:  deps.Installed,
		parser:     parser,
		now:        now,
	}, nil
}

type resolved struct {
	snapshot  *api.CatalogSnapshot
	source    string
	notice    string
	fetchedAt time.Time
}

// View serves GET /admin/provider-catalog without forcing a remote refresh.
func (m *Module) View(ctx context.Context) (api.CatalogView, error) {
	return m.view(ctx, false)
}

// Refresh serves POST /admin/provider-catalog/refresh, forcing a remote fetch.
func (m *Module) Refresh(ctx context.Context) (api.CatalogView, error) {
	return m.view(ctx, true)
}

func (m *Module) view(ctx context.Context, force bool) (api.CatalogView, error) {
	if m.disabled {
		return api.CatalogView{
			Source:    api.SourceDisabled,
			Notice:    "服务商目录已停用。",
			Tags:      []api.Tag{},
			Providers: []api.Provider{},
		}, nil
	}
	res, err := m.resolve(ctx, force)
	if err != nil {
		return api.CatalogView{}, err
	}
	view := api.CatalogView{
		Source:    res.source,
		Notice:    res.notice,
		Tags:      []api.Tag{},
		Providers: []api.Provider{},
	}
	if !res.fetchedAt.IsZero() {
		view.FetchedAt = res.fetchedAt.UTC().Format(time.RFC3339)
	}
	if res.snapshot == nil {
		return view, nil
	}
	view.UpdatedAt = res.snapshot.UpdatedAt
	view.Tags = append(view.Tags, res.snapshot.Tags...)
	active := m.parser.Active(res.snapshot, m.now())
	if len(active) == 0 {
		return view, nil
	}
	if m.installed == nil || m.protocols == nil {
		return api.CatalogView{}, fmt.Errorf("%w: installed count or protocol support port is not wired", api.ErrUnavailable)
	}
	ids := make([]string, 0, len(active))
	for _, p := range active {
		ids = append(ids, p.ID)
	}
	counts, err := m.installed.Counts(ctx, ids)
	if err != nil {
		return api.CatalogView{}, fmt.Errorf("%w: %v", api.ErrUnavailable, err)
	}
	for _, p := range active {
		item := p
		item.InstalledCount = counts[p.ID]
		item.Models = make([]api.Model, 0, len(p.Models))
		for _, model := range p.Models {
			model.Supported = m.protocols.Supported(model.Protocol, model.Capability)
			model.UnsupportedReason = ""
			if !model.Supported {
				model.UnsupportedReason = api.UnsupportedProtocolReason
			}
			if model.PriceTiers == nil {
				model.PriceTiers = []api.PriceTier{}
			}
			item.Models = append(item.Models, model)
		}
		view.Providers = append(view.Providers, item)
	}
	return view, nil
}

// resolve returns the snapshot that backs one request and labels its real
// provenance. "live" is set only after a successful fetch+parse in this call.
func (m *Module) resolve(ctx context.Context, force bool) (resolved, error) {
	m.mu.Lock()
	now := m.now()
	if !force && m.snapshot != nil && now.Sub(m.fetchedAt) <= api.CatalogTTL {
		snapshot := m.snapshot
		fetchedAt := m.fetchedAt
		m.mu.Unlock()
		return resolved{
			snapshot:  snapshot,
			source:    api.SourceCache,
			notice:    "使用本地缓存目录。",
			fetchedAt: fetchedAt,
		}, nil
	}
	etag := m.etag
	fetcher := m.fetch
	m.mu.Unlock()

	body, etag, notModified, err := m.fetchCatalog(ctx, fetcher, etag)
	if err != nil {
		m.mu.Lock()
		m.lastError = err.Error()
		cached := m.snapshot
		fetchedAt := m.fetchedAt
		m.mu.Unlock()
		if cached != nil {
			return resolved{
				snapshot:  cached,
				source:    api.SourceCache,
				notice:    "远程目录暂不可用，正在使用缓存。",
				fetchedAt: fetchedAt,
			}, nil
		}
		if force {
			return resolved{}, fmt.Errorf("%w: %v", api.ErrUnavailable, err)
		}
		return resolved{
			source: api.SourceUnavailable,
			notice: "无法访问远程服务商目录，请点击刷新重试。",
		}, nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastError = ""
	if notModified && m.snapshot != nil {
		m.fetchedAt = m.now()
		return resolved{
			snapshot:  m.snapshot,
			source:    api.SourceLive,
			fetchedAt: m.fetchedAt,
		}, nil
	}
	snapshot, _, parseErr := m.parser.Parse(body)
	if parseErr != nil {
		m.lastError = parseErr.Error()
		cached := m.snapshot
		fetchedAt := m.fetchedAt
		if cached != nil {
			return resolved{
				snapshot:  cached,
				source:    api.SourceCache,
				notice:    "远程目录格式无效，正在使用缓存。",
				fetchedAt: fetchedAt,
			}, nil
		}
		if force {
			return resolved{}, fmt.Errorf("%w: %v", api.ErrUnavailable, parseErr)
		}
		return resolved{
			source: api.SourceUnavailable,
			notice: "远程目录格式无效，请稍后重试。",
		}, nil
	}
	m.snapshot = snapshot
	m.etag = etag
	m.fetchedAt = m.now()
	return resolved{
		snapshot:  snapshot,
		source:    api.SourceLive,
		fetchedAt: m.fetchedAt,
	}, nil
}

func (m *Module) fetchCatalog(ctx context.Context, fetcher api.CatalogFetcher, etag string) ([]byte, string, bool, error) {
	if fetcher == nil {
		return nil, "", false, errors.New("catalog fetcher is not wired")
	}
	resp, err := fetcher.Fetch(ctx, api.CatalogRequest{URL: m.catalogURL, ETag: etag})
	if err != nil {
		return nil, "", false, err
	}
	if resp.Status == notModifiedStatus {
		return nil, resp.ETag, true, nil
	}
	if resp.Status != okStatus {
		return nil, "", false, fmt.Errorf("catalog source returned HTTP %d", resp.Status)
	}
	if len(resp.Body) > api.MaxCatalogBytes {
		return nil, "", false, errors.New("catalog body exceeds MaxCatalogBytes")
	}
	return resp.Body, resp.ETag, false, nil
}

// Verify serves POST /admin/provider-catalog/{id}/verify.
func (m *Module) Verify(ctx context.Context, providerID string, req api.VerifyRequest) (api.VerifyResult, error) {
	apiKey := strings.TrimSpace(req.APIKey)
	if apiKey == "" {
		return api.VerifyResult{}, fmt.Errorf("%w: api_key is required", api.ErrInvalidInput)
	}
	provider, err := m.activeProvider(ctx, providerID)
	if err != nil {
		return api.VerifyResult{}, err
	}
	if m.upstream == nil {
		return api.VerifyResult{}, fmt.Errorf("%w: upstream validator is not wired", api.ErrUnavailable)
	}
	models, err := m.upstream.ValidateKey(ctx, provider.BaseURL, apiKey)
	if err != nil {
		if errors.Is(err, api.ErrInvalidCredentials) || errors.Is(err, api.ErrUpstreamUnavailable) {
			return api.VerifyResult{}, err
		}
		return api.VerifyResult{}, fmt.Errorf("%w: %v", api.ErrUpstreamUnavailable, err)
	}
	upstream := map[string]bool{}
	for _, name := range models {
		key := trimModelPrefix(strings.TrimSpace(name))
		if key != "" {
			upstream[key] = true
		}
	}
	result := api.VerifyResult{
		UpstreamModelCount: len(upstream),
		AvailableModels:    []string{},
		MissingModels:      []string{},
	}
	for _, model := range provider.Models {
		if upstream[model.ProviderModelKey] {
			result.AvailableModels = append(result.AvailableModels, model.ModelKey)
		} else {
			result.MissingModels = append(result.MissingModels, model.ModelKey)
		}
	}
	return result, nil
}

// Install serves POST /admin/provider-catalog/{id}/install.
func (m *Module) Install(ctx context.Context, actor, providerID string, req api.InstallRequest) (api.InstallResult, error) {
	apiKey := strings.TrimSpace(req.APIKey)
	if apiKey == "" {
		return api.InstallResult{}, fmt.Errorf("%w: api_key is required", api.ErrInvalidInput)
	}
	name := strings.TrimSpace(req.Name)
	if len([]rune(name)) > maxChannelNameRunes {
		return api.InstallResult{}, fmt.Errorf("%w: name exceeds %d runes", api.ErrInvalidInput, maxChannelNameRunes)
	}
	globalBasisPoints, err := m.parser.MarkupBasisPoints(req.MarkupPercent)
	if err != nil {
		return api.InstallResult{}, fmt.Errorf("%w: %v", api.ErrInvalidInput, err)
	}
	if len(req.Models) == 0 {
		return api.InstallResult{}, fmt.Errorf("%w: at least one model is required", api.ErrInvalidInput)
	}
	byKey := make(map[string]api.Model, len(req.Models))
	for _, choice := range req.Models {
		key := strings.TrimSpace(choice.ModelKey)
		if key == "" {
			return api.InstallResult{}, fmt.Errorf("%w: model_key is required", api.ErrInvalidInput)
		}
		if choice.MarkupPercent != nil {
			if _, bpErr := m.parser.MarkupBasisPoints(*choice.MarkupPercent); bpErr != nil {
				return api.InstallResult{}, fmt.Errorf("%w: %v", api.ErrInvalidInput, bpErr)
			}
		}
		if _, duplicated := byKey[key]; duplicated {
			return api.InstallResult{}, fmt.Errorf("%w: duplicate model_key %q", api.ErrInvalidInput, key)
		}
		byKey[key] = api.Model{}
	}
	provider, err := m.activeProvider(ctx, providerID)
	if err != nil {
		return api.InstallResult{}, err
	}
	if m.installer == nil || m.protocols == nil {
		return api.InstallResult{}, fmt.Errorf("%w: channel installer or protocol support port is not wired", api.ErrUnavailable)
	}
	recommended := make(map[string]api.Model, len(provider.Models))
	for _, model := range provider.Models {
		recommended[model.ModelKey] = model
	}
	installModels := make([]api.ChannelInstallModel, 0, len(req.Models))
	for _, choice := range req.Models {
		entry, ok := recommended[choice.ModelKey]
		if !ok {
			return api.InstallResult{}, fmt.Errorf("%w: model %q is not in the provider's recommended list", api.ErrInvalidInput, choice.ModelKey)
		}
		if !m.protocols.Supported(entry.Protocol, entry.Capability) {
			return api.InstallResult{}, fmt.Errorf("%w: model %q protocol is unsupported", api.ErrInvalidInput, entry.ModelKey)
		}
		basisPoints := globalBasisPoints
		if choice.MarkupPercent != nil {
			basisPoints, err = m.parser.MarkupBasisPoints(*choice.MarkupPercent)
			if err != nil {
				return api.InstallResult{}, fmt.Errorf("%w: %v", api.ErrInvalidInput, err)
			}
		}
		tiers := make([]api.ChannelPriceTier, 0, len(entry.PriceTiers))
		for _, tier := range entry.PriceTiers {
			cost := m.parser.CostOf(tier)
			sale, err := m.parser.ApplyMarkup(cost, basisPoints)
			if err != nil {
				return api.InstallResult{}, fmt.Errorf("%w: %v", api.ErrInvalidInput, err)
			}
			tiers = append(tiers, api.ChannelPriceTier{
				Selector:        tier.Selector,
				BillingMode:     tier.BillingMode,
				Cost:            cost,
				Sale:            sale,
				PriceConfigured: true,
				Enabled:         true,
			})
		}
		installModels = append(installModels, api.ChannelInstallModel{
			ModelKey:         entry.ModelKey,
			ProviderModelKey: entry.ProviderModelKey,
			DisplayName:      entry.DisplayName,
			Capability:       entry.Capability,
			Protocol:         entry.Protocol,
			PriceTiers:       tiers,
		})
	}
	if name == "" {
		name = provider.Name
	}
	out, err := m.installer.Install(ctx, api.ChannelInstallRequest{
		Actor:      actor,
		ProviderID: provider.ID,
		Name:       name,
		BaseURL:    provider.BaseURL,
		APIKey:     apiKey,
		APIFormat:  "openai",
		Enabled:    req.Enabled,
		Models:     installModels,
	})
	if err != nil {
		if _, classified := errclass.Classify(err); classified {
			return api.InstallResult{}, err
		}
		return api.InstallResult{}, fmt.Errorf("%w: %v", api.ErrUnavailable, err)
	}
	if out.ChannelID == "" {
		return api.InstallResult{}, fmt.Errorf("%w: channel installer returned no channel id", api.ErrUnavailable)
	}
	return api.InstallResult{
		ChannelID:           out.ChannelID,
		ChannelName:         out.ChannelName,
		InstalledModelCount: out.InstalledModelCount,
	}, nil
}

func (m *Module) activeProvider(ctx context.Context, providerID string) (api.Provider, error) {
	res, err := m.resolve(ctx, false)
	if err != nil {
		return api.Provider{}, err
	}
	if res.snapshot == nil {
		return api.Provider{}, fmt.Errorf("%w: catalog is unavailable", api.ErrUnavailable)
	}
	provider, ok := m.parser.FindActive(res.snapshot, strings.TrimSpace(providerID), m.now())
	if !ok {
		return api.Provider{}, fmt.Errorf("%w: provider %q does not exist or its promotion period ended", api.ErrNotFound, providerID)
	}
	return provider, nil
}

func trimModelPrefix(value string) string {
	return strings.TrimPrefix(value, "models/")
}
