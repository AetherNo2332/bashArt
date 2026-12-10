package bootstrap

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// The production CLI is composed from the real checkpoint codec and registered
// tool catalog. Missing authorities fail closed; no app fallback exists.
func legacyFixtureNewStep17CanvasCLI(repo *repository.Repository, codec runops.CLICodec, catalog canvasruntime.CLIHost) (*runops.CLI, error) {
	if repo == nil || legacyFixtureStep17CanvasNil(codec) || legacyFixtureStep17CanvasNil(catalog) {
		return nil, runops.ErrUnavailable
	}
	return runops.NewCLI(&legacyFixtureStep17CanvasCLIHost{repo: repo, codec: codec}, catalog)
}

type legacyFixtureStep17CanvasCLIHost struct {
	repo  *repository.Repository
	codec runops.CLICodec
}

var _ runops.CLISessionPort = (*legacyFixtureStep17CanvasCLIHost)(nil)

// Row JSON omits journal/transcript by design. Keep both explicitly in the codec
// envelope, or resuming a CLI would silently lose canonical receipts and events.
type legacyFixtureStep17CanvasCLIEnvelope struct {
	Row        *model.CloudAgentExecution      `json:"row"`
	Journal    []model.CloudAgentEventRecord   `json:"journal"`
	Transcript []model.CloudAgentMessageRecord `json:"transcript"`
}

func legacyFixtureStep17CanvasCLIEncode(row *model.CloudAgentExecution) (json.RawMessage, error) {
	if row == nil {
		return nil, runops.ErrUnavailable
	}
	return json.Marshal(legacyFixtureStep17CanvasCLIEnvelope{Row: row, Journal: row.Journal, Transcript: row.Transcript})
}

func legacyFixtureStep17CanvasCLIDecode(raw json.RawMessage) (*model.CloudAgentExecution, error) {
	var envelope legacyFixtureStep17CanvasCLIEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, err
	}
	if envelope.Row == nil {
		return nil, runops.ErrUnavailable
	}
	envelope.Row.Journal, envelope.Row.Transcript = envelope.Journal, envelope.Transcript
	return envelope.Row, nil
}

func legacyFixtureStep17CanvasCLISession(row *model.CloudAgentExecution) (runops.CLISession, error) {
	raw, err := legacyFixtureStep17CanvasCLIEncode(row)
	if err != nil {
		return runops.CLISession{}, err
	}
	return runops.CLISession{ID: row.ID, UserID: row.UserID, CanvasID: row.CanvasID, Engine: row.Engine, Snapshot: raw}, nil
}

func (h *legacyFixtureStep17CanvasCLIHost) RequireCanvas(userID, canvasID string) error {
	if h == nil || h.repo == nil {
		return runops.ErrUnavailable
	}
	_, err := h.repo.CanvasProjectForUser(userID, canvasID)
	return err
}

func (h *legacyFixtureStep17CanvasCLIHost) Load(userID, sessionID string) (runops.CLISession, error) {
	if h == nil || h.repo == nil {
		return runops.CLISession{}, runops.ErrUnavailable
	}
	row, err := h.repo.CloudAgent(userID, sessionID)
	if err != nil {
		return runops.CLISession{}, err
	}
	return legacyFixtureStep17CanvasCLISession(row)
}

func (h *legacyFixtureStep17CanvasCLIHost) Create(seed runops.CLISeed) (runops.CLISession, error) {
	if h == nil || h.repo == nil || legacyFixtureStep17CanvasNil(h.codec) {
		return runops.CLISession{}, runops.ErrUnavailable
	}
	now := time.Now()
	row := &model.CloudAgentExecution{ID: seed.ID, UserID: seed.UserID, CanvasID: seed.CanvasID, Engine: runops.CLIEngine,
		Status: "completed", Title: "Canvas CLI", Revision: 1, CreatedAt: now, UpdatedAt: now}
	initial, err := legacyFixtureStep17CanvasCLIEncode(row)
	if err != nil {
		return runops.CLISession{}, err
	}
	raw, err := h.codec.NewCheckpoint(seed, initial)
	if err != nil {
		return runops.CLISession{}, err
	}
	row, err = legacyFixtureStep17CanvasCLIDecode(raw)
	if err != nil {
		return runops.CLISession{}, err
	}
	if row.ID != seed.ID || row.UserID != seed.UserID || row.CanvasID != seed.CanvasID || row.Engine != runops.CLIEngine {
		return runops.CLISession{}, runops.ErrUnavailable
	}
	if err := h.repo.EnsureCloudAgent(row); err != nil {
		return runops.CLISession{}, err
	}
	return legacyFixtureStep17CanvasCLISession(row)
}

func (h *legacyFixtureStep17CanvasCLIHost) Execution(session runops.CLISession) (runops.CLIExecution, error) {
	if h == nil || h.repo == nil || legacyFixtureStep17CanvasNil(h.codec) {
		return nil, runops.ErrUnavailable
	}
	staged, err := h.codec.OpenCheckpoint(session.Snapshot)
	if err != nil {
		return nil, err
	}
	if legacyFixtureStep17CanvasNil(staged) || staged.RunID() != session.ID {
		return nil, runops.ErrUnavailable
	}
	return &legacyFixtureStep17CanvasCLIExecution{CLIStagedExecution: staged, host: h, session: session}, nil
}

type legacyFixtureStep17CanvasCLIExecution struct {
	runops.CLIStagedExecution
	host    *legacyFixtureStep17CanvasCLIHost
	session runops.CLISession
}

// Close uses the latest revision, matching the legacy CLI CAS path. Export saves
// against that exact row; the mutation callback never reads a root repository.
func (e *legacyFixtureStep17CanvasCLIExecution) Close() error {
	latest, err := e.host.repo.CloudAgent(e.session.UserID, e.session.ID)
	if err != nil {
		return err
	}
	return e.host.repo.MutateCloudAgent(e.session.UserID, e.session.ID, latest.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		completed := *current
		completed.Status = "completed"
		baseline, err := legacyFixtureStep17CanvasCLIEncode(&completed)
		if err != nil {
			return err
		}
		raw, err := e.Export(baseline)
		if err != nil {
			return err
		}
		next, err := legacyFixtureStep17CanvasCLIDecode(raw)
		if err != nil {
			return err
		}
		if next.ID != current.ID || next.UserID != current.UserID || next.CanvasID != current.CanvasID || next.Engine != current.Engine || next.Revision != current.Revision || next.Status != "completed" {
			return runops.ErrUnavailable
		}
		// Copy only cloudAgentSave-owned checkpoint/index columns. All control and
		// archival fields stay on the exact current transaction row, including json:-.
		current.Status = "completed"
		current.CanvasID, current.ActiveTaskID, current.MediaTaskID = next.CanvasID, next.ActiveTaskID, next.MediaTaskID
		current.ParentID, current.Title = next.ParentID, next.Title
		current.StateJSON = next.StateJSON
		current.CheckpointVersion, current.EventCount, current.MessageCount = next.CheckpointVersion, next.EventCount, next.MessageCount
		current.Journal, current.Transcript = next.Journal, next.Transcript
		return nil
	})
}
