// Package videoprocessing owns provider video transformation admission and duration facts.
package videoprocessing

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

const MetadataKey = "videoProcessing"

var ErrRuntimeUnavailable = errors.New("video processing runtime unavailable")
var errDeferredLookup = errors.New("model lookup deferred to channel admission")

type deferredLookupError struct{ cause error }

func (e deferredLookupError) Error() string        { return e.cause.Error() }
func (e deferredLookupError) Unwrap() error        { return e.cause }
func (e deferredLookupError) Is(target error) bool { return target == errDeferredLookup }

// DeferModelLookupError retains the existing channel-admission handling of
// persistence lookup errors; encoding and host failures must still propagate.
func DeferModelLookupError(err error) error {
	if err == nil {
		return nil
	}
	return deferredLookupError{cause: err}
}

type ProcessingModel struct {
	ProtocolID string
	Name       string
	Processing bool
	Video      *generation.VideoCapabilityConfig
}
type ModelLookup interface {
	ProcessingModel(string, string) (ProcessingModel, error)
}
type ResourceReader interface {
	ResourceForUser(string, string) (*model.Resource, error)
}
type BillingPort interface {
	BillingOrder(string) (*model.BillingOrder, error)
	SettleBillingWithAudioDuration(string, string, int64) error
}
type Dependencies struct {
	Models    ModelLookup
	Resources ResourceReader
	Billing   BillingPort
	Decrypt   func(string) (string, error)
}
type Service struct {
	models  ModelLookup
	repo    ResourceReader
	billing BillingPort
	decrypt func(string) (string, error)
}
type PreparedInput struct {
	Input   json.RawMessage
	Prompt  string
	Handled bool
}
type videoProcessingAdmission struct{ Prompt string }

func New(deps Dependencies) (*Service, error) {
	if isNil(deps.Models) || isNil(deps.Resources) || isNil(deps.Billing) || deps.Decrypt == nil {
		return nil, ErrRuntimeUnavailable
	}
	return &Service{models: deps.Models, repo: deps.Resources, billing: deps.Billing, decrypt: deps.Decrypt}, nil
}
func isNil(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return false
}
func (s *Service) available() bool {
	return s != nil && !isNil(s.models) && !isNil(s.repo) && !isNil(s.billing) && s.decrypt != nil
}
func decodeRaw(raw json.RawMessage, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err != nil {
			return err
		}
		return errors.New("video processing input JSON has trailing data")
	}
	return nil
}
func (s *Service) PrepareRaw(userID string, raw json.RawMessage) (PreparedInput, error) {
	if !s.available() {
		return PreparedInput{}, ErrRuntimeUnavailable
	}
	var input map[string]any
	if err := decodeRaw(raw, &input); err != nil {
		return PreparedInput{}, err
	}
	admission, err := s.prepareVideoProcessingTask(userID, input)
	if err != nil {
		return PreparedInput{}, err
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return PreparedInput{}, err
	}
	result := PreparedInput{Input: encoded, Handled: admission != nil}
	if admission != nil {
		result.Prompt = admission.Prompt
	}
	return result, nil
}

type NormalizedOptions struct {
	Options json.RawMessage
	FPSBand string
}

func NormalizeOptionsRaw(processing *generation.VideoProcessingConfig, raw json.RawMessage) (NormalizedOptions, error) {
	if processing == nil {
		return NormalizedOptions{}, errors.New("video processing config is nil")
	}
	var options map[string]any
	if err := decodeRaw(raw, &options); err != nil {
		return NormalizedOptions{}, err
	}
	if options == nil {
		options = map[string]any{}
	}
	band, err := normalizeVideoProcessingOptions(processing, options)
	if err != nil {
		return NormalizedOptions{}, err
	}
	encoded, err := json.Marshal(options)
	if err != nil {
		return NormalizedOptions{}, err
	}
	return NormalizedOptions{Options: encoded, FPSBand: band}, nil
}
func ValidateSourceSize(width, height int) error {
	return validateVideoProcessingSourceSize(width, height)
}

func stringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}
