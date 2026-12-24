package assembly

import (
	"context"

	assetsapi "bashart/backend/capability/assets/api"
	"bashart/backend/capability/identity"
	"bashart/backend/foundation/outbound"
)

// assetsDirectory adapts identity's read-only user directory onto the assets
// UserDirectory port. Identity keeps the masking rule and the account facts;
// assets projects only the user name / display name / email it lists.
type assetsDirectory struct {
	identity *identity.Module
}

func (d assetsDirectory) BatchByIDs(ctx context.Context, ids []string) (map[string]assetsapi.UserSummary, error) {
	if d.identity == nil {
		return map[string]assetsapi.UserSummary{}, nil
	}
	profiles, err := d.identity.BatchByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]assetsapi.UserSummary, len(profiles))
	for _, profile := range profiles {
		out[profile.UserID] = assetsapi.UserSummary{
			UserName:    profile.Username,
			DisplayName: profile.DisplayName,
			Email:       profile.Email,
		}
	}
	return out, nil
}

func (d assetsDirectory) SearchIDs(ctx context.Context, query string, limit int) ([]string, error) {
	if d.identity == nil {
		return nil, nil
	}
	return d.identity.SearchIDs(ctx, query, limit)
}

// assetsFetcher adapts the hardened outbound client onto the assets
// RemoteFetcher port. SSRF guard, scheme allowlist, redirect policy and body
// cap stay in foundation/outbound; the capability hands over the source URL and
// the byte ceiling.
type assetsFetcher struct {
	client *outbound.Client
}

func (f assetsFetcher) Fetch(ctx context.Context, sourceURL string, _ int64) ([]byte, error) {
	if f.client == nil {
		return nil, errclassInternal("assembly.assets.fetcher", "outbound client is not wired")
	}
	response, err := f.client.Get(ctx, sourceURL)
	if err != nil {
		return nil, err
	}
	return response.Body, nil
}
