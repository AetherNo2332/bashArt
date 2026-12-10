package pi

import (
	"encoding/json"
	agentcontext "yingce/backend/internal/agent/context"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

// CompactionMessageView is the delivered-interjection projection of one
// projected compaction message. Delivery state stays in the host; the owner
// only asks whether this message was already handed to the worker.
type CompactionMessageView struct {
	Role, Source, Content string
}

// CompactionStartOperationFacts carries what the host already knows before the
// start operation begins: the run checkpoint projection, its compaction budget
// and the counters that gate a new operation. Session rows load through a port
// because they must be read after the leased run is resolved.
type CompactionStartOperationFacts struct {
	RunID               string
	Input               CompactionStart
	KeepRecentTokens    int
	SummaryOutputTokens int
	Rules               CompactionRules
	Count, Limit        int
	ActiveOperation     string
	HasActive           bool
	Checkpoint          agentruntime.Checkpoint
}

// CompactionStartPatch is the validated request the host adopts in memory
// before saving. Messages is the projected canonical suffix with interjection
// source tags already applied.
type CompactionStartPatch struct {
	OperationID    string
	Session        CompactionSession
	Checkpoint     agentruntime.Checkpoint
	Native         *NativeCompaction
	NativeFallback string
	Messages       json.RawMessage
	Event          CompactionRequestedEvent
}

// CompactionStartOperationPorts are function fields only: the owner never sees
// a Host, a repository or GORM. LoadSession reads the leased-run session rows,
// Prepare adopts the patch into host state, Event records the requested event
// in the same in-memory state, Save commits it with the host's run revision and
// View resolves the operation after the save.
type CompactionStartOperationPorts struct {
	LoadSession  func() (CompactionSession, []EntryRow, error)
	Interjection func(CompactionMessageView) bool
	Fallback     func(agentruntime.Checkpoint, json.RawMessage) (agentcontext.Checkpoint, error)
	Prepare      func(CompactionStartPatch) error
	Event        func(CompactionRequestedEvent) error
	Save         func() error
	View         func(string) (*CompactionView, error)
}

type CompactionStartOwner struct {
	Facts CompactionStartOperationFacts
	Ports CompactionStartOperationPorts
}

// Run validates the worker request, projects the active branch, prepares the
// optional native boundary and delegates the gate, replay and save ordering to
// BeginCompaction. A replay of an existing operation returns the committed view
// without preparing, tagging or saving again.
func (o CompactionStartOwner) Run() (*CompactionView, error) {
	if err := o.ready(); err != nil {
		return nil, err
	}
	if err := ValidateCompactionStart(o.Facts.Input); err != nil {
		return nil, err
	}
	session, entries, err := o.Ports.LoadSession()
	if err != nil {
		return nil, err
	}
	plan, err := o.plan(session, entries)
	if err != nil {
		return nil, err
	}
	facts := CompactionStartFacts{RunID: o.Facts.RunID, OperationID: plan.operationID, Session: session,
		Count: o.Facts.Count, Limit: o.Facts.Limit, HasActive: o.Facts.HasActive, Existing: plan.existing}
	if o.Facts.HasActive {
		facts.ActiveOperation = o.Facts.ActiveOperation
	}
	return BeginCompaction(o.Facts.Input, facts, CompactionStartPorts{
		Prepare: func() error { return o.prepare(plan) },
		Save:    o.Ports.Save,
		View:    func() (*CompactionView, error) { return o.Ports.View(plan.operationID) },
	})
}

func (o CompactionStartOwner) ready() error {
	p := o.Ports
	if p.LoadSession == nil || p.Interjection == nil || p.Fallback == nil || p.Prepare == nil || p.Event == nil || p.Save == nil || p.View == nil {
		return ErrOwnerUnavailable
	}
	if o.Facts.Rules.IsTransient == nil {
		return ErrOwnerUnavailable
	}
	return nil
}

// compactionStartPlan is the side-effect-free preparation: branch projection,
// optional native boundary, operation identity and an existing committed entry.
type compactionStartPlan struct {
	operationID string
	existing    *CompactionCommitEntry
	session     CompactionSession
	source      cloudAgentPiCompactionSource
	native      *NativeCompaction
	fallback    string
}

func (o CompactionStartOwner) plan(session CompactionSession, entries []EntryRow) (compactionStartPlan, error) {
	var plan compactionStartPlan
	input := o.Facts.Input
	branch, err := ActiveCompactionBranch(entries, input.ActiveLeafID)
	if err != nil {
		return plan, kernel.BadAuthRequest("Pi 压缩活动分支无效")
	}
	raw, err := CompactionSourceForBranch(branch, input.ActiveLeafID, o.Facts.KeepRecentTokens, o.Facts.Rules)
	if err != nil {
		return plan, kernel.BadAuthRequest("Pi 压缩上下文无效")
	}
	if err := json.Unmarshal(raw, &plan.source); err != nil {
		return plan, err
	}
	native, nativeFallback, err := PrepareNativeStart(input.Preparation, func() (*NativeCompaction, error) {
		native, updated, err := PreparedNativeSource(input.Preparation, input.TokensBefore, raw, branch)
		if err != nil {
			return nil, err
		}
		return native, json.Unmarshal(updated, &plan.source)
	})
	if err != nil {
		return plan, err
	}
	plan.operationID = CompactionOperationID(session.ID, o.Facts.RunID, input, plan.source.SourceDigest)
	plan.session = session
	plan.native, plan.fallback = native, nativeFallback
	if existing, found := FindCompactionEntry(compactionEntryRows(entries), plan.operationID); found {
		plan.existing = &existing
	}
	return plan, nil
}

// prepare runs after BeginCompaction's gate: it tags delivered interjections,
// builds the durable request and fallback from the same projected branch, then
// adopts the patch and records the requested event before the host saves.
func (o CompactionStartOwner) prepare(plan compactionStartPlan) error {
	for _, message := range plan.source.Messages {
		if o.Ports.Interjection(compactionMessageView(message)) {
			message[agentcontext.ContextSourceKey] = "user_interjection"
		}
	}
	sourceRaw, err := json.Marshal(plan.source)
	if err != nil {
		return err
	}
	messages, err := json.Marshal(plan.source.Messages)
	if err != nil {
		return err
	}
	request, err := RequestCompactionCheckpoint(o.Facts.Checkpoint, o.Facts.Input, plan.session, plan.operationID, sourceRaw, messages,
		plan.native, plan.fallback, o.Facts.SummaryOutputTokens, func(projected agentruntime.Checkpoint) (agentcontext.Checkpoint, error) {
			return o.Ports.Fallback(projected, messages)
		})
	if err != nil {
		return err
	}
	patch := CompactionStartPatch{OperationID: plan.operationID, Session: plan.session, Checkpoint: request.Checkpoint,
		Native: request.Native, NativeFallback: plan.fallback, Messages: messages, Event: request.Event}
	if err := o.Ports.Prepare(patch); err != nil {
		return err
	}
	return o.Ports.Event(patch.Event)
}

func compactionMessageView(message map[string]any) CompactionMessageView {
	return CompactionMessageView{Role: stringField(message, "role"), Source: stringField(message, agentcontext.ContextSourceKey), Content: stringField(message, "content")}
}

func compactionEntryRows(entries []EntryRow) []json.RawMessage {
	raw := make([]json.RawMessage, 0, len(entries))
	for _, entry := range entries {
		raw = append(raw, json.RawMessage(entry.EntryJSON))
	}
	return raw
}
