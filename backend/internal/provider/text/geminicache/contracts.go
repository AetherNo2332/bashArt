package geminicache

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
)

const OfficialInterface = "gemini-generate-content"
const cacheTTL = "3600s"
const formatVersion = "v2"
const createTimeout = 3 * time.Second
const deleteTimeout = 2 * time.Second
const lockTimeout = 750 * time.Millisecond
const leaseTTL = 10 * time.Second

var ErrNotFound = errors.New("Gemini cache record not found")
var ErrUnavailable = errors.New("Gemini cache dependencies unavailable")

type Config struct {
	InterfaceType, APIKey, BaseURL, APIFormat, Model, ChannelID string
	Headers                                                     []outbound.OutboundHeader
}
type CacheResponse struct {
	Name       string `json:"name"`
	ExpireTime string `json:"expireTime"`
}
type Store interface {
	Find(context.Context, string, string) (*model.CloudAgentGeminiCache, error)
	Upsert(context.Context, *model.CloudAgentGeminiCache) error
	DeleteIfResourceMatches(context.Context, string, string, string) (bool, error)
}
type Coordinator interface {
	AcquireWithWait(context.Context, string, int, time.Duration) (func(), error)
}

// Operations capture the original execution Config at the composition boundary;
// neither private generation settings nor callbacks take a JSON round trip.
type Operations struct {
	Create  func(context.Context, json.RawMessage) (CacheResponse, error)
	Delete  func(context.Context, string) error
	Execute func(context.Context, json.RawMessage) ([]byte, error)
	Warn    func(string, error)
}
type Dependencies struct {
	Store       Store
	Coordinator Coordinator
}
type Runtime struct {
	store       Store
	coordinator Coordinator
	mu          sync.Mutex
	locks       map[string]*keyLock
}
type keyLock struct {
	token chan struct{}
	refs  int
}

func nilDependency(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Chan, reflect.Map, reflect.Slice:
		return r.IsNil()
	}
	return false
}
func NewRuntime(d Dependencies) (*Runtime, error) {
	if nilDependency(d.Store) {
		return nil, ErrUnavailable
	}
	if d.Coordinator != nil && nilDependency(d.Coordinator) {
		return nil, ErrUnavailable
	}
	return &Runtime{store: d.Store, coordinator: d.Coordinator, locks: make(map[string]*keyLock)}, nil
}
