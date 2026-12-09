package runops

import (
	"context"
	"encoding/json"
	"fmt"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvascommand"
	"yingce/backend/internal/canvascommand/facade"
	"yingce/backend/internal/platform"
)

// FacadeScope freezes identity and read-only admission facts for one call.
// Checkpoint is opaque outside the owning media runtime; it is never written back.
type FacadeScope struct {
	UserID, CanvasID, RunID, PermissionMode string
	Call                                    canvasruntime.Call
	Step, CallIndex                         int
	Checkpoint                              json.RawMessage
	Policy                                  platform.RuntimePolicySetting
}
type FacadeEvent struct {
	RunID, Kind string
	Payload     json.RawMessage
}

// FacadeState owns only command effects. The caller publishes it inside the same
// transaction, using compared patches; canonical and unrelated fields stay owned by the host.
type FacadeState struct {
	CanvasRead           json.RawMessage   `json:"canvasRead,omitempty"`
	ServerSnapshotHashes map[string]string `json:"serverSnapshotHashes,omitempty"`
	MediaBatch           json.RawMessage   `json:"mediaBatch,omitempty"`
	Events               []FacadeEvent     `json:"-"`
}

func (s *FacadeState) Event(runID, kind string, payload json.RawMessage) {
	s.Events = append(s.Events, FacadeEvent{runID, kind, append(json.RawMessage(nil), payload...)})
}
func (s *FacadeState) SnapshotHashes() map[string]string {
	if s.ServerSnapshotHashes == nil {
		s.ServerSnapshotHashes = map[string]string{}
	}
	return s.ServerSnapshotHashes
}

type FacadeFieldSnapshot interface {
	DeliveredField(path, output string) (nodeID, key string, node json.RawMessage, revision int64, ok bool)
}
type FacadeRead struct {
	Result   json.RawMessage
	Output   string
	Snapshot FacadeFieldSnapshot
}

// Every callback is bound to the caller's current store transaction by cmd.
type FacadePorts struct {
	Revision        func(string, string) (int64, error)
	Read            func(canvascommand.Call) (FacadeRead, error)
	Validate        func(canvascommand.Call, json.RawMessage) error
	Write           func(canvascommand.Call) (json.RawMessage, error)
	Preview         func(canvascommand.Call, json.RawMessage) (canvascommand.Preview, error)
	RecordRevisions func(json.RawMessage, []string) (json.RawMessage, error)
	ResolveCreated  func(string) (string, error)
	Generate        canvascommand.GeneratePort
}
type facadeDeliveredField struct {
	Node     json.RawMessage
	Revision int64
}
type CommandSession struct {
	scope   FacadeScope
	state   *FacadeState
	ports   FacadePorts
	reads   map[string]FacadeRead
	fields  map[string]map[string]facadeDeliveredField
	created map[string]string
}

func NewCommandSession(scope FacadeScope, state *FacadeState, ports FacadePorts) *CommandSession {
	return &CommandSession{scope: scope, state: state, ports: ports}
}
func (s *CommandSession) Container() facade.Container {
	return facade.Container{Compiler: s, Catalog: s, Freshness: s, WriteValidation: s, Read: s, Write: s, Preview: s, Filter: s, Footprint: s, ReadLedger: s, Generate: s, NodeRef: s,
		ExpectedFreshnessVersion: canvasruntime.CloudAgentReadFreshnessVersion, NextOpID: func(_ string, index int) string { return fmt.Sprintf("op-%d", index+1) }}
}
func CompileFacade() facade.Facade {
	s := &CommandSession{}
	return facade.New(facade.Container{Compiler: s, Catalog: s})
}
func (s *CommandSession) Context() canvascommand.Context {
	c := canvascommand.Context{UserID: s.scope.UserID, CanvasID: s.scope.CanvasID, PermissionMode: s.scope.PermissionMode}
	if s.state != nil && len(s.state.CanvasRead) > 0 {
		var ledger *canvasruntime.CanvasReadLedger
		if json.Unmarshal(s.state.CanvasRead, &ledger) == nil && ledger != nil {
			c.Freshness = &canvascommand.Freshness{Version: ledger.Version, Revision: ledger.Revision, Partial: ledger.Partial}
		}
	}
	return c
}
func (s *CommandSession) Compile(command string) ([]canvascommand.CompiledStep, error) {
	return canvasruntime.Compile(command)
}
func (s *CommandSession) Known(name string) bool       { return agentadapter.Known(name) }
func (s *CommandSession) Sensitive(name string) bool   { return agentadapter.Sensitive(name) }
func (s *CommandSession) Destructive(name string) bool { return agentadapter.Destructive(name) }
func (s *CommandSession) ReadNames() []string          { return agentadapter.Names(false) }
func (s *CommandSession) Action(name string) string    { return agentadapter.Action(name) }
func (s *CommandSession) Ledger(_ context.Context, userID, canvasID string) (*canvascommand.Freshness, error) {
	if userID != s.scope.UserID || canvasID != s.scope.CanvasID {
		return nil, ErrUnavailable
	}
	return s.Context().Freshness, nil
}
func (s *CommandSession) CurrentRevision(_ context.Context, userID, canvasID string) (int64, error) {
	if s.ports.Revision == nil {
		return 0, ErrUnavailable
	}
	return s.ports.Revision(userID, canvasID)
}
func facadeCommand(call canvascommand.Call) string {
	if call.Command != "" {
		return call.Command
	}
	var args struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal(call.Arguments, &args)
	return args.Command
}
func (s *CommandSession) Read(_ context.Context, call canvascommand.Call) (any, error) {
	if s.state == nil || s.ports.Read == nil {
		return nil, ErrUnavailable
	}
	steps, err := canvasruntime.CanvasCommandCompile(facadeCommand(call))
	if err != nil {
		return nil, err
	}
	for _, step := range steps {
		if len(step.Pipeline) > 0 {
			return nil, canvasruntime.CanvasCommandError("command", "unsupported", "只读原子函数不执行管道过滤；请经 canvas 门面执行，由过滤段真实消费上一段输出")
		}
	}
	read, err := s.ports.Read(call)
	if err != nil {
		return nil, err
	}
	if s.reads == nil {
		s.reads = map[string]FacadeRead{}
	}
	s.reads[call.ID] = read
	return facadeResult(read.Result)
}
func facadeResult(raw json.RawMessage) (any, error) {
	var value any
	err := json.Unmarshal(raw, &value)
	return value, err
}
func (s *CommandSession) ValidateWrite(_ context.Context, _ canvascommand.Context, call canvascommand.Call) error {
	if s.state == nil || s.ports.Validate == nil {
		return ErrUnavailable
	}
	return s.ports.Validate(call, s.state.CanvasRead)
}
func (s *CommandSession) Write(_ context.Context, _ canvascommand.Context, call canvascommand.Call) (any, error) {
	if s.state == nil || s.ports.Write == nil {
		return nil, ErrUnavailable
	}
	raw, err := s.ports.Write(call)
	if err != nil {
		return nil, err
	}
	var body struct {
		Preview agentadapter.MutationPreview `json:"preview"`
	}
	if err = json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	for _, item := range body.Preview.Items {
		if item.Operation == "new" && item.NodeID != "" {
			if s.created == nil {
				s.created = map[string]string{}
			}
			s.created[call.ID] = item.NodeID
			break
		}
	}
	return facadeResult(raw)
}
func (s *CommandSession) Prepare(_ context.Context, _ canvascommand.Context, call canvascommand.Call) (canvascommand.Preview, error) {
	if s.state == nil || s.ports.Preview == nil {
		return canvascommand.Preview{}, ErrUnavailable
	}
	return s.ports.Preview(call, s.state.CanvasRead)
}
func (s *CommandSession) Filter(_ context.Context, name string, args []string, numbered bool, source, input string) (string, error) {
	out, err := agentadapter.FilterText(name, args, numbered, source, input)
	return out, canvasruntime.CanvasCommandCompatError(err)
}
func (s *CommandSession) Footprint(_ context.Context, call canvascommand.Call, output string) map[string][]string {
	if s.state == nil {
		return nil
	}
	steps, err := canvasruntime.CanvasCommandCompile(facadeCommand(call))
	if err != nil || len(steps) != 1 {
		return nil
	}
	step := steps[0]
	if step.Name != "cat" || step.Number || step.Redirect != "" || len(step.Args) != 1 || len(step.Pipeline) != 0 {
		return nil
	}
	read, ok := s.reads[call.ID]
	if !ok || missing(read.Snapshot) || read.Output != output {
		return nil
	}
	id, key, node, revision, ok := read.Snapshot.DeliveredField(step.Args[0], output)
	if !ok || id == "" || key == "" {
		return nil
	}
	if s.fields == nil {
		s.fields = map[string]map[string]facadeDeliveredField{}
	}
	if s.fields[id] == nil {
		s.fields[id] = map[string]facadeDeliveredField{}
	}
	s.fields[id][key] = facadeDeliveredField{node, revision}
	return map[string][]string{id: []string{key}}
}
func (s *CommandSession) RecordFields(_ context.Context, userID, canvasID string, _ int64, footprints map[string][]string) error {
	if s.state == nil || userID != s.scope.UserID || canvasID != s.scope.CanvasID {
		return ErrUnavailable
	}
	var ledger *canvasruntime.CanvasReadLedger
	if len(s.state.CanvasRead) > 0 {
		if err := json.Unmarshal(s.state.CanvasRead, &ledger); err != nil {
			return err
		}
	}
	entities := make([]string, 0, len(footprints))
	for id, keys := range footprints {
		for _, key := range keys {
			read, ok := s.fields[id][key]
			if !ok {
				continue
			}
			var node map[string]any
			if err := json.Unmarshal(read.Node, &node); err != nil {
				return err
			}
			ledger = canvasruntime.CloudAgentReadLedgerRecordFields(ledger, node, read.Revision, []string{key})
		}
		if id != "" {
			entities = append(entities, "node:"+id)
		}
	}
	if s.ports.RecordRevisions == nil {
		return ErrUnavailable
	}
	raw, err := json.Marshal(ledger)
	if err != nil {
		return err
	}
	raw, err = s.ports.RecordRevisions(raw, entities)
	if err != nil {
		return err
	}
	s.state.CanvasRead = raw
	return nil
}
func (s *CommandSession) CreatedNodeID(callID string) string { return s.created[callID] }
func (s *CommandSession) ResolveCreatedNode(_ context.Context, _ canvascommand.Context, call canvascommand.Call) (string, error) {
	if s.ports.ResolveCreated == nil {
		return "", ErrUnavailable
	}
	return s.ports.ResolveCreated(call.Command)
}
func (s *CommandSession) PrepareGenerate(ctx context.Context, c canvascommand.Context, call canvascommand.Call, ref *canvascommand.Call) (canvascommand.GeneratePreview, error) {
	if missing(s.ports.Generate) {
		return canvascommand.GeneratePreview{}, ErrUnavailable
	}
	return s.ports.Generate.PrepareGenerate(ctx, c, call, ref)
}
func (s *CommandSession) SubmitGenerate(ctx context.Context, c canvascommand.Context, call canvascommand.Call, ref *canvascommand.Call) (any, error) {
	if missing(s.ports.Generate) {
		return nil, ErrUnavailable
	}
	return s.ports.Generate.SubmitGenerate(ctx, c, call, ref)
}
