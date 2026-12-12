package handler

import (
	"net/http"
	"net/url"
	"time"

	"yingce/backend/internal/model"
)

// SystemProxyModel contains only the model facts used by the relay.
type SystemProxyModel struct {
	Protocol    model.ChannelInterfaceType
	Capability  string
	BillingMode string
}

type SystemProxyBillingPort interface {
	RefundBilling(string, string) error
	MarkBillingUncertain(string, string) error
}

type SystemProxyLogPort interface {
	EnrichAPICallLog(*model.ApiCallLog, []byte)
	LogAPICall(model.ApiCallLog) error
}

type SystemProxyPort interface {
	SystemProxyBillingPort
	SystemProxyLogPort
	SystemChannel(string) (*model.ModelChannel, error)
	RequireUserChannelAccess(*model.User, string) error
	SystemChannelHasProtocol(string, model.ChannelInterfaceType) (bool, error)
	SystemChannelModel(string, string) (*SystemProxyModel, error)
	SystemProxyDeclaredPostPaths(model.ChannelInterfaceType) []string
	ValidateChannelOutboundURL(string) (*url.URL, error)
	OutboundHTTPClientForChannel(time.Duration, *url.URL, string) *http.Client
	ApplySystemProxyAuth(*http.Request, *model.ModelChannel, model.ChannelInterfaceType) error
	ReserveProxyBillingWithBody(string, string, string, string, string, string, int64, []byte) (*model.BillingOrder, error)
	MarkBillingRunning(string) error
	SettleBilling(string, string) error
}

type SystemProxyPorts struct {
	Identity CurrentUserReader
	Proxy    SystemProxyPort
}
