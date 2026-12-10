package drama

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
)

func decodeJSON(raw json.RawMessage, out any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(out); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		if err != nil {
			return err
		}
		return fmt.Errorf("drama JSON contains multiple values")
	}
	return nil
}

func (s *Runtime) modelCapability(choice ModelChoice) (*generation.ModelCapabilityConfig, error) {
	raw, err := s.models.CapabilityRaw(choice)
	if err != nil {
		return nil, err
	}
	var value *generation.ModelCapabilityConfig
	if err := decodeJSON(raw, &value); err != nil {
		return nil, err
	}
	return value, nil
}

func (s *Runtime) routeCatalogSnapshot() (*logicalmodel.CatalogSnapshot, error) {
	raw, err := s.models.RouteCatalogStateRaw()
	if err != nil {
		return nil, err
	}
	return logicalmodel.DecodeRouteCatalogState(raw)
}

func (s *Runtime) modelCatalog(access *logicalmodel.Access, intent *logicalmodel.Intent) (*logicalmodel.ModelCatalogResponse, error) {
	raw, err := json.Marshal(intent)
	if err != nil {
		return nil, err
	}
	raw, err = s.models.ModelCatalogStateRaw(access, raw)
	if err != nil {
		return nil, err
	}
	return logicalmodel.DecodeCatalogState(raw)
}

func (s *Runtime) publicLogicalModels(access *logicalmodel.Access, intent *logicalmodel.Intent) ([]logicalmodel.PublicLogicalModel, error) {
	raw, err := json.Marshal(intent)
	if err != nil {
		return nil, err
	}
	raw, err = s.models.PublicLogicalModelsStateRaw(access, raw)
	if err != nil {
		return nil, err
	}
	var out []logicalmodel.PublicLogicalModel
	if err := decodeJSON(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Runtime) resolveLogicalModel(access *logicalmodel.Access, id string, intent logicalmodel.Intent) (*logicalmodel.RoutedModel, error) {
	raw, err := json.Marshal(intent)
	if err != nil {
		return nil, err
	}
	raw, err = s.models.ResolveTaskLogicalModelStateRaw(access, id, raw, nil)
	if err != nil {
		return nil, err
	}
	return logicalmodel.DecodeRoutedState(raw)
}

func (s *Runtime) quoteLogicalModel(userID, id string, intent logicalmodel.Intent) (*logicalmodel.LogicalModelQuote, error) {
	raw, err := json.Marshal(intent)
	if err != nil {
		return nil, err
	}
	raw, err = s.models.QuoteLogicalModelRaw(userID, id, raw)
	return decodeQuote(raw, err)
}

func (s *Runtime) quoteChannelModel(userID string, request logicalmodel.ChannelModelQuoteRequest) (*logicalmodel.LogicalModelQuote, error) {
	raw, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	raw, err = s.models.QuoteChannelModelRaw(userID, raw)
	return decodeQuote(raw, err)
}

func decodeQuote(raw json.RawMessage, err error) (*logicalmodel.LogicalModelQuote, error) {
	if err != nil {
		return nil, err
	}
	var value *logicalmodel.LogicalModelQuote
	if err := decodeJSON(raw, &value); err != nil {
		return nil, err
	}
	return value, nil
}
