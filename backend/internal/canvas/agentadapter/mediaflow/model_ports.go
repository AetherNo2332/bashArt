package mediaflow

import (
	"encoding/json"

	"yingce/backend/internal/logicalmodel"
)

// Catalogs and quotes are current, user-authorized projections, not cached
// admission grants. Record lookup must distinguish missing rows from outages.
type ModelPort interface {
	SigningKey() ([]byte, error)
	SelectionRecord(userID, recordID string) (SelectionRecord, error)
	CatalogRaw(userID string, system bool) (json.RawMessage, error)
	LogicalModelsRaw(userID string, system bool) (json.RawMessage, error)
	ProjectDefault(userID, canvasID, mode string) (string, error)
	QuoteRaw(userID string, request json.RawMessage) (json.RawMessage, error)
	CapabilityRaw(channelID, modelKey string) (json.RawMessage, error)
	VideoOperations(logicalModelID, channelID, modelKey string) ([]string, string, error)
}
type SelectionRecord struct {
	ID             string
	ChannelID      string
	ModelKey       string
	ModelEnabled   bool
	ChannelExists  bool
	ChannelEnabled bool
	Allowed        bool
}
type preparedQuote struct {
	Intent logicalmodel.Intent
	Quote  *logicalmodel.LogicalModelQuote
}
type QueryOptions struct {
	View      string
	Offset    int
	Limit     int
	DetailIDs []string
}

// Opaque spec maps and model detail extensions stay encoded across this API.
func (r *Runtime) QueryModels(userID string, intentRaw, requested, known json.RawMessage, options QueryOptions) (json.RawMessage, error) {
	if r == nil || missing(r.deps.Models) {
		return nil, ErrUnavailable
	}
	var intent logicalmodel.Intent
	if err := json.Unmarshal(intentRaw, &intent); err != nil {
		return nil, err
	}
	parsed, err := parseCloudAgentModelQueryOptions(options.View, options.Offset, options.Limit, options.DetailIDs)
	if err != nil {
		return nil, err
	}
	req, err := object(requested)
	if err != nil {
		return nil, err
	}
	var facts map[string]any
	if len(known) > 0 {
		facts, err = object(known)
		if err != nil {
			return nil, err
		}
	}
	result, err := r.cloudAgentModelQueryWithKnown(userID, intent, req, facts, parsed)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func ParseQueryOptions(view string, offset, limit int, detailIDs []string) (QueryOptions, error) {
	options, err := parseCloudAgentModelQueryOptions(view, offset, limit, detailIDs)
	return QueryOptions{View: string(options.View), Offset: options.Offset, Limit: options.Limit, DetailIDs: options.DetailIDs}, err
}
