package resource

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

// storedMediaIngestor applies the canonical ingest decision and replaces inline
// payloads with durable resource descriptors using an admitted storage callback.
type storedMediaIngestor struct {
	Planner *assets.MediaIngestor
	Decode  func(string) (string, []byte, error)
	Store   func(string, assets.GeneratedMediaPlan, []byte, int64, bool) (*model.Resource, error)
}

func (s storedMediaIngestor) PersistResult(userID string, raw json.RawMessage, legacy bool) (json.RawMessage, error) {
	if s.Decode == nil || s.Store == nil {
		return nil, errors.New("stored media dependencies are unavailable")
	}
	var value map[string]interface{}
	if err := decodeStoredJSON(raw, &value); err != nil {
		return nil, err
	}
	if value == nil {
		return json.RawMessage("{}"), nil
	}
	mode := assets.GeneratedValueMode
	if legacy {
		mode = assets.LegacyValueMode
	}
	stored, err := s.persistValue(userID, value, mode)
	if err != nil {
		return nil, err
	}
	return json.Marshal(stored)
}
func (s storedMediaIngestor) PersistValue(userID string, raw json.RawMessage) (json.RawMessage, error) {
	if s.Decode == nil || s.Store == nil {
		return nil, errors.New("stored media dependencies are unavailable")
	}
	var value interface{}
	if err := decodeStoredJSON(raw, &value); err != nil {
		return nil, err
	}
	stored, err := s.persistValue(userID, value, assets.GeneratedValueMode)
	if err != nil {
		return nil, err
	}
	return json.Marshal(stored)
}
func (s storedMediaIngestor) persistValue(userID string, value interface{}, mode assets.PersistValueMode) (interface{}, error) {
	switch item := value.(type) {
	case []interface{}:
		for index, child := range item {
			stored, err := s.persistValue(userID, child, mode)
			if err != nil {
				return nil, err
			}
			item[index] = stored
		}
		return item, nil
	case map[string]interface{}:
		if raw := assets.InlineMediaValue(item); raw != "" {
			mimeType, data, err := s.Decode(raw)
			if err != nil && !mode.SkipInvalidDataURL {
				return nil, err
			}
			if err == nil {
				plan := assets.PlanGeneratedMedia(mimeType, data, assets.IntValue(item["width"]), assets.IntValue(item["height"]))
				// Browser delivery is disabled for this legacy persistence request:
				// the actual ingest policy requires a durable stored descriptor.
				decision := s.Planner.Plan(context.Background(), assets.MediaCandidate{Bytes: data, MimeType: mimeType}, false, time.Now())
				if decision.Mode != assets.MediaOriginStore {
					return nil, errors.New("生成内容未进入持久化路径")
				}
				resource, err := s.Store(userID, plan, data, int64(assets.IntValue(item["durationMs"])), mode.EnforceQuota)
				if err != nil {
					return nil, fmt.Errorf("生成内容写入资源存储失败：%w", err)
				}

				resourceURL := assets.FileURL(resource.ID)
				for _, key := range []string{"dataUrl", "content", "url", "coverUrl"} {
					if text, ok := item[key].(string); ok && (text == raw || strings.HasPrefix(text, "blob:")) {
						item[key] = resourceURL
					}
				}
				if _, ok := item["dataUrl"]; ok {
					item["dataUrl"] = assets.FileURL(resource.ID)
				}
				item["url"] = resourceURL
				item["storageKey"] = "resource:" + resource.ID
				item["resourceId"] = resource.ID
				item["mediaDescriptor"] = assets.StoredMediaDescriptor(resource)
				item["bytes"] = resource.Size
				item["mimeType"] = resource.MimeType
				item["width"] = resource.Width
				item["height"] = resource.Height
			}
		}
		for key, child := range item {
			stored, err := s.persistValue(userID, child, mode)
			if err != nil {
				return nil, err
			}
			item[key] = stored
		}
		return item, nil
	default:
		return value, nil
	}
}

func decodeStoredJSON(raw json.RawMessage, dst any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err != nil {
			return err
		}
		return errors.New("unexpected trailing JSON value")
	}
	return nil
}
