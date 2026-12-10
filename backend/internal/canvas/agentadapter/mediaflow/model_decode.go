package mediaflow

import (
	"encoding/json"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/providercatalog"
)

func (r *Runtime) catalog(userID string, system bool) (*providercatalog.ModelCatalogResponse, error) {
	raw, err := r.deps.Models.CatalogRaw(userID, system)
	if err != nil {
		return nil, err
	}
	return logicalmodel.DecodeCatalogState(raw)
}
func (r *Runtime) logicalModels(userID string, system bool) ([]logicalmodel.PublicLogicalModel, error) {
	raw, err := r.deps.Models.LogicalModelsRaw(userID, system)
	if err != nil {
		return nil, err
	}
	var values []logicalmodel.PublicLogicalModel
	err = logicalmodel.DecodeStateJSON(raw, &values)
	return values, err
}
func (r *Runtime) modelQuote(userID string, request logicalmodel.ChannelModelQuoteRequest) (preparedQuote, error) {
	raw, err := json.Marshal(request)
	if err != nil {
		return preparedQuote{}, err
	}
	encoded, err := r.deps.Models.QuoteRaw(userID, raw)
	if err != nil {
		return preparedQuote{}, err
	}
	var prepared preparedQuote
	err = logicalmodel.DecodeStateJSON(encoded, &prepared)
	return prepared, err
}
func (r *Runtime) capability(channel, key string) (*generation.ModelCapabilityConfig, error) {
	return mediaDecode[*generation.ModelCapabilityConfig](r.deps.Models.CapabilityRaw(channel, key))
}
