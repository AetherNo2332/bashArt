package runops

import (
	"encoding/json"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// CLISessionHost owns the CLI session rows and checkpoint envelope. The codec
// keeps journal and transcript explicit because row JSON omits both.
type CLISessionHost struct {
	repo  *repository.Repository
	codec CLICodec
}

var _ CLISessionPort = (*CLISessionHost)(nil)

func NewCLISessionHost(repo *repository.Repository, codec CLICodec) (*CLISessionHost, error) {
	if repo == nil || missing(codec) {
		return nil, ErrUnavailable
	}
	return &CLISessionHost{repo: repo, codec: codec}, nil
}

// Row JSON omits journal/transcript by design. Keep both explicitly in the codec
// envelope, or resuming a CLI would silently lose canonical receipts and events.
type cliEnvelope struct {
	Row        *model.CloudAgentExecution      `json:"row"`
	Journal    []model.CloudAgentEventRecord   `json:"journal"`
	Transcript []model.CloudAgentMessageRecord `json:"transcript"`
}

func cliEncode(row *model.CloudAgentExecution) (json.RawMessage, error) {
	if row == nil {
		return nil, ErrUnavailable
	}
	return json.Marshal(cliEnvelope{Row: row, Journal: row.Journal, Transcript: row.Transcript})
}

func cliDecode(raw json.RawMessage) (*model.CloudAgentExecution, error) {
	var envelope cliEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, err
	}
	if envelope.Row == nil {
		return nil, ErrUnavailable
	}
	envelope.Row.Journal, envelope.Row.Transcript = envelope.Journal, envelope.Transcript
	return envelope.Row, nil
}

func cliSession(row *model.CloudAgentExecution) (CLISession, error) {
	raw, err := cliEncode(row)
	if err != nil {
		return CLISession{}, err
	}
	return CLISession{ID: row.ID, UserID: row.UserID, CanvasID: row.CanvasID, Engine: row.Engine, Snapshot: raw}, nil
}

func (h *CLISessionHost) RequireCanvas(userID, canvasID string) error {
	if h == nil || h.repo == nil {
		return ErrUnavailable
	}
	_, err := h.repo.CanvasProjectForUser(userID, canvasID)
	return err
}

func (h *CLISessionHost) Load(userID, sessionID string) (CLISession, error) {
	if h == nil || h.repo == nil {
		return CLISession{}, ErrUnavailable
	}
	row, err := h.repo.CloudAgent(userID, sessionID)
	if err != nil {
		return CLISession{}, err
	}
	return cliSession(row)
}

func (h *CLISessionHost) Create(seed CLISeed) (CLISession, error) {
	if h == nil || h.repo == nil || missing(h.codec) {
		return CLISession{}, ErrUnavailable
	}
	now := time.Now()
	row := &model.CloudAgentExecution{ID: seed.ID, UserID: seed.UserID, CanvasID: seed.CanvasID, Engine: CLIEngine,
		Status: "completed", Title: "Canvas CLI", Revision: 1, CreatedAt: now, UpdatedAt: now}
	initial, err := cliEncode(row)
	if err != nil {
		return CLISession{}, err
	}
	raw, err := h.codec.NewCheckpoint(seed, initial)
	if err != nil {
		return CLISession{}, err
	}
	row, err = cliDecode(raw)
	if err != nil {
		return CLISession{}, err
	}
	if row.ID != seed.ID || row.UserID != seed.UserID || row.CanvasID != seed.CanvasID || row.Engine != CLIEngine {
		return CLISession{}, ErrUnavailable
	}
	if err := h.repo.EnsureCloudAgent(row); err != nil {
		return CLISession{}, err
	}
	return cliSession(row)
}

func (h *CLISessionHost) Execution(session CLISession) (CLIExecution, error) {
	if h == nil || h.repo == nil || missing(h.codec) {
		return nil, ErrUnavailable
	}
	staged, err := h.codec.OpenCheckpoint(session.Snapshot)
	if err != nil {
		return nil, err
	}
	if missing(staged) || staged.RunID() != session.ID {
		return nil, ErrUnavailable
	}
	return &cliExecution{CLIStagedExecution: staged, host: h, session: session}, nil
}

type cliExecution struct {
	CLIStagedExecution
	host    *CLISessionHost
	session CLISession
}

// Close uses the latest revision, matching the legacy CLI CAS path. Export saves
// against that exact row; the mutation callback never reads a root repository.
func (e *cliExecution) Close() error {
	latest, err := e.host.repo.CloudAgent(e.session.UserID, e.session.ID)
	if err != nil {
		return err
	}
	return e.host.repo.MutateCloudAgent(e.session.UserID, e.session.ID, latest.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		completed := *current
		completed.Status = "completed"
		baseline, err := cliEncode(&completed)
		if err != nil {
			return err
		}
		raw, err := e.Export(baseline)
		if err != nil {
			return err
		}
		next, err := cliDecode(raw)
		if err != nil {
			return err
		}
		if next.ID != current.ID || next.UserID != current.UserID || next.CanvasID != current.CanvasID || next.Engine != current.Engine || next.Revision != current.Revision || next.Status != "completed" {
			return ErrUnavailable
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
