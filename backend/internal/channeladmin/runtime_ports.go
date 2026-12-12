package channeladmin

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/protocol"
)

var ErrRuntimeUnavailable = errors.New("渠道管理运行时未配置")
var ErrChannelNotFound = errors.New("渠道不存在")
var ErrPriceConflict = errors.New("渠道模型价格版本冲突")
var ErrOrderChanged = errors.New("渠道排序已变化")

// StorePort keeps persistence snapshots private to the domain/cmd adapter.
// Snapshots explicitly include credentials and JSON-hidden persistence fields.
type StorePort interface {
	NextPrefixedID(string) (string, error)
	ChannelModels(string, bool) (json.RawMessage, error)
	ChannelModelsByIDs([]string) (json.RawMessage, error)
	SystemChannels(bool) (json.RawMessage, error)
	SystemChannelsByIDs([]string, bool) (json.RawMessage, error)
	AdminSystemChannel(string) (json.RawMessage, error)
	UpdateChannelModelSalePrices(json.RawMessage) error
	UpdateChannelModelProtocols(json.RawMessage) error
	CreateMissingChannelModels(json.RawMessage) (int64, error)
	SyncChannelModelNames(string, time.Time) error
	SaveChannelOrder(string, []string, []string) error
	AppendChannelAudit(AuditRecord) error
}

type AuditRecord struct {
	ActorID    string
	Action     string
	TargetType string
	TargetID   string
	Summary    string
	Metadata   json.RawMessage
}

type RouteCatalogInvalidator interface{ InvalidateRouteCatalog() }

type CatalogHTTPRequest struct {
	URL     string
	Headers []outbound.OutboundHeader
}

type CatalogHTTPPort interface {
	FetchChannelCatalog(context.Context, CatalogHTTPRequest) ([]byte, error)
}

type PricingValidationPort interface {
	ValidateImagePriceSelector(json.RawMessage, json.RawMessage) (json.RawMessage, error)
	ValidateCreditCostPricing(string, string, model.CreditCostPricing) error
	ValidateTokenPrices(string, int64, int64, int64, int64) error
}

type ScreenSpecPort interface {
	NormalizeVideoScreenSpec(json.RawMessage, string) (json.RawMessage, error)
}

type RuntimeDependencies struct {
	ScreenSpec ScreenSpecPort
	Pricing    PricingValidationPort
	Store      StorePort
	Registry   protocol.ProtocolRegistryPort
	Routes     RouteCatalogInvalidator
	ModelTests ModelTestPort
	Catalog    CatalogHTTPPort
}

func nilRuntimePort(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return v.IsNil()
	}
	return false
}
