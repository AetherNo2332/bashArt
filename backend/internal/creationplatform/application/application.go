package application

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider/text"
	taskmod "yingce/backend/internal/task"
	workflowtools "yingce/backend/internal/tools/workflow"
)

var ErrApplicationUnavailable = errors.New("creation application is not configured")
var ErrRunNotFound = errors.New("creation record not found")
var ErrCreationConflict = errors.New("creation revision conflict")
var ErrInsufficientCredits = errors.New("creation insufficient credits")
var ErrActiveTaskLimit = errors.New("creation active task limit")
var ErrLogicalModelUnavailable = errors.New("creation model unavailable")

type Application struct {
	store      RunStore
	prepare    TaskPreparer
	secrets    SecretProtector
	policy     RunPolicy
	canvas     CanvasAccess
	locker     sync.Locker
	references *ReferenceService
	wake       func()
}

func missing(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return v.IsNil()
	}
	return false
}

func NewApplication(o ApplicationOptions) (*Application, error) {
	for _, dependency := range []any{o.Store, o.Prepare, o.Secrets, o.Policy, o.Canvas, o.Locker, o.References} {
		if missing(dependency) {
			return nil, ErrApplicationUnavailable
		}
	}
	return &Application{store: o.Store, prepare: o.Prepare, secrets: o.Secrets, policy: o.Policy, canvas: o.Canvas, locker: o.Locker, references: o.References, wake: o.Wake}, nil
}

func (s *Application) ready() error {
	if s == nil || missing(s.store) || missing(s.prepare) || missing(s.secrets) || missing(s.policy) || missing(s.canvas) || missing(s.locker) || s.references == nil {
		return ErrApplicationUnavailable
	}
	return nil
}

// CreationRequest preserves the HTTP schema with opaque JSON at document boundaries.
type CreationRequest struct {
	CreationGuard
	ClientKey            string             `json:"clientKey"`
	CanvasID             string             `json:"canvasId"`
	Revision             int64              `json:"revision"`
	ExpectedEpoch        int64              `json:"expectedEpoch"`
	State                json.RawMessage    `json:"state"`
	Status               string             `json:"status"`
	ProposalVersion      int64              `json:"proposalVersion"`
	Proposal             json.RawMessage    `json:"proposal"`
	Ops                  []CreationCanvasOp `json:"ops"`
	ItemKey              string             `json:"itemKey"`
	Request              TaskRequest        `json:"request"`
	SubmissionIDs        []string           `json:"submissionIds"`
	SubmissionID         string             `json:"submissionId"`
	ExpectedSnapshotHash string             `json:"expectedSnapshotHash"`
	Document             json.RawMessage    `json:"document"`
}

type CreationCanvasOp struct {
	Type         string          `json:"type"`
	ID           string          `json:"id,omitempty"`
	NodeType     string          `json:"nodeType,omitempty"`
	Title        string          `json:"title,omitempty"`
	Position     json.RawMessage `json:"position,omitempty"`
	X            *float64        `json:"x,omitempty"`
	Y            *float64        `json:"y,omitempty"`
	Width        *float64        `json:"width,omitempty"`
	Height       *float64        `json:"height,omitempty"`
	Metadata     json.RawMessage `json:"metadata,omitempty"`
	Patch        json.RawMessage `json:"patch,omitempty"`
	FromNodeID   string          `json:"fromNodeId,omitempty"`
	ToNodeID     string          `json:"toNodeId,omitempty"`
	FromHandleID string          `json:"fromHandleId,omitempty"`
	ToHandleID   string          `json:"toHandleId,omitempty"`
	IDs          []string        `json:"ids,omitempty"`
}

func decodeCreationRequest(req CreationRequest) (creationRequest, error) {
	raw, err := json.Marshal(req)
	if err != nil {
		return creationRequest{}, err
	}
	var out creationRequest
	err = json.Unmarshal(raw, &out)
	out.Request.TraceID, out.Request.RequestID = req.Request.TraceID, req.Request.RequestID
	return out, err
}

func marshalRaw(value any) json.RawMessage { raw, _ := json.Marshal(value); return raw }
func stringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}
func taskOutput(value model.Task) *model.Task { value = taskmod.PublicTask(value); return &value }

func (s *Application) prepareTask(userID string, request taskIntent, prepared *PreparedTask) (*model.Task, error) {
	wire := request.TaskRequest
	var err error
	wire.Input, err = json.Marshal(request.Input)
	if err != nil {
		return nil, err
	}
	value, err := s.prepare.PrepareCreationTask(userID, wire, nil, "")
	if err != nil {
		return nil, err
	}
	if value.Task == nil {
		return nil, ErrApplicationUnavailable
	}
	*prepared = value
	return value.Task, nil
}

func (s *Application) protectTaskSecrets(input map[string]any) error {
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	raw, err = s.secrets.ProtectTaskSecretsRaw(raw)
	if err != nil {
		return err
	}
	// Matches the original creation path, which decoded persisted task input with Unmarshal.
	var next map[string]any
	if err = json.Unmarshal(raw, &next); err != nil {
		return err
	}
	for key := range input {
		delete(input, key)
	}
	for key, value := range next {
		input[key] = value
	}
	return nil
}

func (s *Application) hydrateTaskMediaReferences(userID string, input map[string]any) error {
	err := s.references.HydrateTaskMediaReferences(userID, input)
	if value, ok := AsError(err); ok {
		return kernel.BadAuthRequest(value.Message)
	}
	return creationError(err)
}

type taskIntent struct {
	TaskRequest
	Input map[string]any `json:"input"`
}

func isUnsupportedCreationRouteRequest(req taskIntent) bool {
	if strings.EqualFold(strings.TrimSpace(req.RouteKind), "workflow") {
		return true
	}
	config, _ := req.Input["config"].(map[string]any)
	return unsupportedInput(config, req.Input)
}

func unsupportedInput(config, input map[string]any) bool {
	channel := strings.TrimSpace(stringValue(config["channelId"]))
	return (channel == "" && workflowtools.IsRunningHubInterface(stringValue(config["interfaceType"]))) || text.IsReplayRequest(input)
}

func canvasDocument(store RunTx, userID, id string) (*model.CanvasProject, json.RawMessage, map[string]any, error) {
	project, raw, err := store.CanvasDocument(userID, id)
	if err != nil {
		return nil, nil, nil, err
	}
	var document map[string]any
	err = json.Unmarshal(raw, &document)
	return project, raw, document, err
}

// CreationConflict is shared by canvas quote and transaction adapters.
func CreationConflict(message string) error { return creationConflict(message) }

var CreationError = creationError
var CreationHash = creationHash
