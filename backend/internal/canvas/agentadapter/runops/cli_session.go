package runops

import (
	"encoding/json"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
)

// CLISession is an ownership projection, not a mutable runtime checkpoint.
type CLISession struct {
	ID, UserID, CanvasID, Engine string
	Snapshot                     json.RawMessage
}

type CLISeed struct {
	ID, UserID, CanvasID, SessionKey string
	Request                          json.RawMessage
}

// CLIStagedExecution retains the existing checkpoint codec. Export encodes the
// staged state against the current CAS row; storage and transactions stay in cmd.
type CLIStagedExecution interface {
	RunID() string
	Approval() (*CLIApproval, error)
	Begin(canvasruntime.Call) error
	InjectToken(canvasruntime.Call) (canvasruntime.Call, error)
	RecordTokenError(canvasruntime.Call, error) error
	Dispatch(canvasruntime.Call) error
	CanonicalContent(string) string
	Export(current json.RawMessage) (json.RawMessage, error)
}

// CLICodec is the remaining checkpoint seam. Its Raw envelope must preserve the
// separate journal and transcript, including fields omitted by row JSON tags.
type CLICodec interface {
	NewCheckpoint(CLISeed, json.RawMessage) (json.RawMessage, error)
	OpenCheckpoint(json.RawMessage) (CLIStagedExecution, error)
}

type CLISessionPort interface {
	RequireCanvas(userID, canvasID string) error
	Load(userID, sessionID string) (CLISession, error)
	Create(CLISeed) (CLISession, error)
	Execution(CLISession) (CLIExecution, error)
}

// CLI owns validation, session identity, canvas ownership and command dispatch.
// Hosts supply persistence and the existing checkpoint execution authority.
type CLI struct {
	sessions CLISessionPort
	catalog  canvasruntime.CLIHost
}

func NewCLI(sessions CLISessionPort, catalog canvasruntime.CLIHost) (*CLI, error) {
	if missing(sessions) || missing(catalog) {
		return nil, ErrUnavailable
	}
	return &CLI{sessions: sessions, catalog: catalog}, nil
}

func (s *CLI) ExecuteCanvasCommand(userID, canvasID, sessionID, command string) (canvas.CLIResult, error) {
	if s == nil || missing(s.sessions) || missing(s.catalog) {
		return canvas.CLIResult{}, ErrUnavailable
	}
	canvasID, err := ValidateCLICommand(canvasID, command)
	if err != nil {
		return canvas.CLIResult{}, err
	}
	if err = s.sessions.RequireCanvas(userID, canvasID); err != nil {
		return canvas.CLIResult{}, kernel.NotFound("画布不存在或无权访问")
	}
	session, err := s.session(userID, canvasID, sessionID)
	if err != nil {
		return canvas.CLIResult{}, err
	}
	operation, err := s.sessions.Execution(session)
	if err != nil {
		return canvas.CLIResult{}, err
	}
	if missing(operation) || operation.RunID() != session.ID {
		return canvas.CLIResult{}, ErrUnavailable
	}
	if receipt, handled, metaErr := canvasruntime.CanvasCLIToolMeta(command, s.catalog); handled {
		if metaErr != nil {
			return canvas.CLIResult{}, metaErr
		}
		return canvas.CLIResult{SessionID: session.ID, Receipt: receipt, Status: "ok"}, nil
	}
	call, ok, err := CLIMakeCall(command, s.catalog)
	if err != nil || !ok {
		return canvas.CLIResult{}, err
	}
	return DispatchCLI(operation, call)
}

func (s *CLI) session(userID, canvasID, sessionID string) (CLISession, error) {
	var session CLISession
	var err error
	if sessionID != "" {
		session, err = s.sessions.Load(userID, sessionID)
		if err != nil {
			return CLISession{}, kernel.NotFound("CLI 会话不存在或无权访问")
		}
	} else {
		key := CLIEngine + "-" + kernel.NewID()
		seed := CLISeed{ID: agentruntime.ExecutionID(userID, key), UserID: userID, CanvasID: canvasID, SessionKey: key}
		seed.Request, err = json.Marshal(CLIRequest(canvasID, key))
		if err != nil {
			return CLISession{}, err
		}
		session, err = s.sessions.Create(seed)
		if err != nil {
			return CLISession{}, err
		}
		if session.ID != seed.ID {
			return CLISession{}, ErrUnavailable
		}
	}
	if session.ID == "" || session.UserID != userID || session.Engine != CLIEngine || session.CanvasID != canvasID {
		return CLISession{}, kernel.NotFound("CLI 会话不属于当前画布")
	}
	return session, nil
}

// CLIRequest owns the standalone CLI session policy; the codec only validates
// and freezes this input using the shared execution checkpoint compiler.
func CLIRequest(canvasID, sessionKey string) agentruntime.CloudAgentRequest {
	req := agentruntime.CloudAgentRequest{CanvasID: canvasID, Prompt: "canvas CLI 调试会话", PermissionMode: "auto",
		ContextScope: []string{"canvas"}, LogicalModelID: CLIEngine, IdempotencyKey: sessionKey}
	req.Budget.MaxCredits = 1
	return req
}
